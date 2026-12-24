package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// PgContractRepository is the PostgreSQL implementation of
// domain.ContractRepository (EP-CONTRACT-GOV canonical contract registry —
// distinct from the code-symbol PgContractRepo used by domainmap). Unlike
// workspace-bound repos (e.g. cardtask, CD-741), it is NOT constructed
// per-workspace: owner_workspace_id is a filter column on a shared table, not
// a connection-level partition (a contract registry is inherently
// cross-workspace).
type PgContractRepository struct {
	pool *pgxpool.Pool
}

var _ domain.ContractRepository = (*PgContractRepository)(nil)

// NewPgContractRepository returns a repository backed by pool. The caller
// must have already applied migration 0112_contracts.
func NewPgContractRepository(pool *pgxpool.Pool) *PgContractRepository {
	return &PgContractRepository{pool: pool}
}

// pgExecQuerier is satisfied by both *pgxpool.Pool and pgx.Tx, so the upsert/
// record-version SQL can run standalone (Save, RecordVersion) or inside a
// transaction (SaveWithVersion) without duplicating the queries.
type pgExecQuerier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const upsertContractSQL = `
	INSERT INTO contracts
		(id, contract_type, owner_workspace_id, owner_domain, version_major, version_minor, version_patch,
		 status, content_hash, vault_path, linked_symbol_fqn, required_env, created_at, updated_at)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
	ON CONFLICT (id) DO UPDATE SET
		contract_type      = EXCLUDED.contract_type,
		owner_domain       = EXCLUDED.owner_domain,
		version_major      = EXCLUDED.version_major,
		version_minor      = EXCLUDED.version_minor,
		version_patch      = EXCLUDED.version_patch,
		status             = EXCLUDED.status,
		content_hash       = EXCLUDED.content_hash,
		vault_path         = EXCLUDED.vault_path,
		linked_symbol_fqn  = EXCLUDED.linked_symbol_fqn,
		required_env       = EXCLUDED.required_env,
		updated_at         = EXCLUDED.updated_at
	WHERE (EXCLUDED.version_major, EXCLUDED.version_minor, EXCLUDED.version_patch)
	    >= (contracts.version_major, contracts.version_minor, contracts.version_patch)`

// execUpsertContract runs the upsert and reports whether a row was written.
// owner_workspace_id is deliberately NOT in the DO UPDATE SET list —
// ownership is immutable after creation, never silently transferred by a
// Save (CD-CONTRACT-A3 review). owner_domain IS in the DO UPDATE SET list —
// unlike workspace, it is a correctable label under the same owner
// (CD-CONTRACT-DOMAIN-REF), used to backfill contracts registered before the
// column existed. Zero rows affected means either a genuine no-op INSERT
// conflict blocked by the version-regression WHERE guard.
func execUpsertContract(ctx context.Context, db pgExecQuerier, c domain.Contract) (int64, error) {
	requiredEnv, err := json.Marshal(c.RequiredEnv)
	if err != nil {
		return 0, fmt.Errorf("marshal required_env: %w", err)
	}
	if c.RequiredEnv == nil {
		requiredEnv = []byte("{}")
	}
	tag, err := db.Exec(ctx, upsertContractSQL,
		c.ID, string(c.ContractType), c.OwnerWorkspaceID, c.OwnerDomain,
		c.Version.Major, c.Version.Minor, c.Version.Patch,
		string(c.Status), c.ContentHash, c.VaultPath, c.LinkedSymbolFQN,
		requiredEnv, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

const insertVersionSQL = `
	INSERT INTO contract_versions (contract_id, version_major, version_minor, version_patch, content_hash, breaking, notes, created_at)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
	ON CONFLICT (contract_id, version_major, version_minor, version_patch) DO NOTHING`

// execRecordVersion inserts e and, when the composite key already existed
// (0 rows affected), verifies the stored content_hash matches e.ContentHash —
// returning ErrVersionHashMismatch when it doesn't, instead of silently
// discarding the divergence (CD-CONTRACT-A3 review).
func execRecordVersion(ctx context.Context, db pgExecQuerier, e domain.ContractVersionEntry) error {
	tag, err := db.Exec(ctx, insertVersionSQL, e.ContractID, e.Version.Major, e.Version.Minor, e.Version.Patch, e.ContentHash, e.Breaking, e.Notes, e.CreatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var existingHash string
	err = db.QueryRow(ctx,
		`SELECT content_hash FROM contract_versions WHERE contract_id=$1 AND version_major=$2 AND version_minor=$3 AND version_patch=$4`,
		e.ContractID, e.Version.Major, e.Version.Minor, e.Version.Patch,
	).Scan(&existingHash)
	if err != nil {
		return err
	}
	if existingHash != e.ContentHash {
		return domain.ErrVersionHashMismatch
	}
	return nil
}

// Save upserts c's metadata without touching the version history — for
// status-only transitions that carry no content/version change.
func (r *PgContractRepository) Save(ctx context.Context, c domain.Contract) error {
	affected, err := execUpsertContract(ctx, r.pool, c)
	if err != nil {
		return fmt.Errorf("contract.pg: save: %w", err)
	}
	if affected == 0 {
		return domain.ErrVersionRegression
	}
	return nil
}

// SaveWithVersion atomically upserts c's current state and records entry in
// the version history, in a single transaction — the write path for every
// actual content change (RegistrationService, CD-CONTRACT-B1).
func (r *PgContractRepository) SaveWithVersion(ctx context.Context, c domain.Contract, entry domain.ContractVersionEntry) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("contract.pg: save-with-version begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	affected, err := execUpsertContract(ctx, tx, c)
	if err != nil {
		return fmt.Errorf("contract.pg: save-with-version upsert: %w", err)
	}
	if affected == 0 {
		return domain.ErrVersionRegression
	}
	if err := execRecordVersion(ctx, tx, entry); err != nil {
		if errors.Is(err, domain.ErrVersionHashMismatch) {
			return err
		}
		return fmt.Errorf("contract.pg: save-with-version record: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("contract.pg: save-with-version commit: %w", err)
	}
	return nil
}

// Get returns a Contract by ID. Returns domain.ErrNotFound when absent.
func (r *PgContractRepository) Get(ctx context.Context, id string) (domain.Contract, error) {
	const q = `
		SELECT id, contract_type, owner_workspace_id, owner_domain, version_major, version_minor, version_patch,
		       status, content_hash, vault_path, linked_symbol_fqn, required_env, created_at, updated_at
		  FROM contracts WHERE id = $1`
	c, err := scanCanonicalContract(r.pool.QueryRow(ctx, q, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Contract{}, domain.ErrNotFound
		}
		return domain.Contract{}, fmt.Errorf("contract.pg: get: %w", err)
	}
	return c, nil
}

// ListByOwner returns every Contract owned by ownerWorkspaceID.
func (r *PgContractRepository) ListByOwner(ctx context.Context, ownerWorkspaceID string) ([]domain.Contract, error) {
	const q = `
		SELECT id, contract_type, owner_workspace_id, owner_domain, version_major, version_minor, version_patch,
		       status, content_hash, vault_path, linked_symbol_fqn, required_env, created_at, updated_at
		  FROM contracts WHERE owner_workspace_id = $1 ORDER BY id ASC`
	return queryCanonicalContracts(ctx, r.pool, q, ownerWorkspaceID)
}

// ListByType returns every Contract of the given ContractType.
func (r *PgContractRepository) ListByType(ctx context.Context, t domain.ContractType) ([]domain.Contract, error) {
	const q = `
		SELECT id, contract_type, owner_workspace_id, owner_domain, version_major, version_minor, version_patch,
		       status, content_hash, vault_path, linked_symbol_fqn, required_env, created_at, updated_at
		  FROM contracts WHERE contract_type = $1 ORDER BY id ASC`
	return queryCanonicalContracts(ctx, r.pool, q, string(t))
}

// RecordVersion appends a history entry standalone (outside a transaction).
// See execRecordVersion for the idempotency/hash-mismatch contract.
func (r *PgContractRepository) RecordVersion(ctx context.Context, e domain.ContractVersionEntry) error {
	if err := execRecordVersion(ctx, r.pool, e); err != nil {
		if errors.Is(err, domain.ErrVersionHashMismatch) {
			return err
		}
		return fmt.Errorf("contract.pg: record-version: %w", err)
	}
	return nil
}

// ListVersions returns the full history for contractID, version ascending.
func (r *PgContractRepository) ListVersions(ctx context.Context, contractID string) ([]domain.ContractVersionEntry, error) {
	const q = `
		SELECT contract_id, version_major, version_minor, version_patch, content_hash, breaking, notes, created_at
		  FROM contract_versions WHERE contract_id = $1
		 ORDER BY version_major ASC, version_minor ASC, version_patch ASC`
	rows, err := r.pool.Query(ctx, q, contractID)
	if err != nil {
		return nil, fmt.Errorf("contract.pg: list-versions: %w", err)
	}
	defer rows.Close()
	var out []domain.ContractVersionEntry
	for rows.Next() {
		var e domain.ContractVersionEntry
		if err := rows.Scan(&e.ContractID, &e.Version.Major, &e.Version.Minor, &e.Version.Patch, &e.ContentHash, &e.Breaking, &e.Notes, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("contract.pg: list-versions scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

type canonicalContractScanner interface {
	Scan(dest ...any) error
}

func scanCanonicalContract(s canonicalContractScanner) (domain.Contract, error) {
	var (
		c            domain.Contract
		contractType string
		status       string
		requiredEnv  []byte
	)
	err := s.Scan(
		&c.ID, &contractType, &c.OwnerWorkspaceID, &c.OwnerDomain,
		&c.Version.Major, &c.Version.Minor, &c.Version.Patch,
		&status, &c.ContentHash, &c.VaultPath, &c.LinkedSymbolFQN,
		&requiredEnv, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return domain.Contract{}, err
	}
	c.ContractType = domain.ContractType(contractType)
	c.Status = domain.ContractStatus(status)
	if len(requiredEnv) > 0 && string(requiredEnv) != "{}" {
		var re map[string][]string
		if uerr := json.Unmarshal(requiredEnv, &re); uerr != nil {
			return domain.Contract{}, fmt.Errorf("unmarshal required_env: %w", uerr)
		}
		c.RequiredEnv = domain.NormalizeRequiredEnv(re)
	}
	return c, nil
}

func queryCanonicalContracts(ctx context.Context, pool *pgxpool.Pool, q string, arg string) ([]domain.Contract, error) {
	rows, err := pool.Query(ctx, q, arg)
	if err != nil {
		return nil, fmt.Errorf("contract.pg: query: %w", err)
	}
	defer rows.Close()
	var out []domain.Contract
	for rows.Next() {
		c, err := scanCanonicalContract(rows)
		if err != nil {
			return nil, fmt.Errorf("contract.pg: query scan: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
