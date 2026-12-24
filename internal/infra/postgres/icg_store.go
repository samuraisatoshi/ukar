package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ icg.Store = (*PgICGStore)(nil)

// pgQuerier is the subset of pgxpool.Pool/pgx.Tx used by every query method
// below. Swapping q from the pool to a live pgx.Tx (see RunInSnapshotTx) scopes
// every read to that single transaction's consistent snapshot, without any
// query method needing to know whether it's running inside a tx or not.
type pgQuerier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// PgICGStore implements icg.Store using pgxpool. q is normally pool itself;
// RunInSnapshotTx swaps it to a pgx.Tx for the duration of a snapshot read.
type PgICGStore struct {
	pool *pgxpool.Pool
	q    pgQuerier
}

func NewPgICGStore(pool *pgxpool.Pool) *PgICGStore { return &PgICGStore{pool: pool, q: pool} }

// RunInSnapshotTx runs fn against a Store scoped to a single REPEATABLE READ,
// read-only transaction — every List*/Get* call fn makes through txStore sees
// one consistent snapshot of the database, immune to concurrent writes landing
// mid-read (CD-ICG-SNAPSHOT-EXPORT-RESTORE). Write methods are never called by
// Export, so a read-only transaction is sufficient and cheaper than read-write.
func (s *PgICGStore) RunInSnapshotTx(ctx context.Context, fn func(ctx context.Context, txStore icg.Store) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("icg: begin snapshot tx: %w", err)
	}
	txStore := &PgICGStore{pool: s.pool, q: tx}
	if err := fn(ctx, txStore); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("icg: commit snapshot tx: %w", err)
	}
	return nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func icgNotFound(err error, sentinel error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return sentinel
	}
	return err
}

func icgDuplicate(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func jsonOrNull(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("{}")
	}
	return b
}

// ─── EntityType ───────────────────────────────────────────────────────────────
// Global catalog, intentionally not workspace-scoped — shared across every
// workspace (see icg.Store's Templates comment for the same rationale).

func (s *PgICGStore) UpsertEntityType(ctx context.Context, t icg.EntityType) error {
	schema := jsonOrNull(t.MetadataSchema)
	parents := t.ParentTypes
	if parents == nil {
		parents = []string{}
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_entity_types (id, label, parent_types, metadata_schema)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			label           = EXCLUDED.label,
			parent_types    = EXCLUDED.parent_types,
			metadata_schema = EXCLUDED.metadata_schema
	`, t.ID, t.Label, parents, []byte(schema))
	return err
}

func (s *PgICGStore) GetEntityType(ctx context.Context, id string) (icg.EntityType, error) {
	var t icg.EntityType
	var schema []byte
	err := s.q.QueryRow(ctx, `
		SELECT id, label, parent_types, metadata_schema, created_at
		FROM icg_entity_types WHERE id = $1
	`, id).Scan(&t.ID, &t.Label, &t.ParentTypes, &schema, &t.CreatedAt)
	if err != nil {
		return t, icgNotFound(err, icg.ErrTypeNotFound)
	}
	t.MetadataSchema = schema
	return t, nil
}

func (s *PgICGStore) ListEntityTypes(ctx context.Context) ([]icg.EntityType, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id, label, parent_types, metadata_schema, created_at
		FROM icg_entity_types ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.EntityType
	for rows.Next() {
		var t icg.EntityType
		var schema []byte
		if err := rows.Scan(&t.ID, &t.Label, &t.ParentTypes, &schema, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.MetadataSchema = schema
		out = append(out, t)
	}
	return out, rows.Err()
}

// ─── RelationType ─────────────────────────────────────────────────────────────
// Global catalog, same rationale as EntityType above.

func (s *PgICGStore) UpsertRelationType(ctx context.Context, t icg.RelationType) error {
	from := t.FromTypes
	to := t.ToTypes
	if from == nil {
		from = []string{}
	}
	if to == nil {
		to = []string{}
	}
	card := t.Cardinality
	if card == "" {
		card = "many-to-many"
	}
	_, err := s.q.Exec(ctx, `
		INSERT INTO icg_relation_types (id, label, from_types, to_types, cardinality)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET
			label       = EXCLUDED.label,
			from_types  = EXCLUDED.from_types,
			to_types    = EXCLUDED.to_types,
			cardinality = EXCLUDED.cardinality
	`, t.ID, t.Label, from, to, card)
	return err
}

func (s *PgICGStore) GetRelationType(ctx context.Context, id string) (icg.RelationType, error) {
	var t icg.RelationType
	err := s.q.QueryRow(ctx, `
		SELECT id, label, from_types, to_types, cardinality, created_at
		FROM icg_relation_types WHERE id = $1
	`, id).Scan(&t.ID, &t.Label, &t.FromTypes, &t.ToTypes, &t.Cardinality, &t.CreatedAt)
	if err != nil {
		return t, icgNotFound(err, icg.ErrRelationTypeNotFound)
	}
	return t, nil
}

func (s *PgICGStore) ListRelationTypes(ctx context.Context) ([]icg.RelationType, error) {
	rows, err := s.q.Query(ctx, `
		SELECT id, label, from_types, to_types, cardinality, created_at
		FROM icg_relation_types ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.RelationType
	for rows.Next() {
		var t icg.RelationType
		if err := rows.Scan(&t.ID, &t.Label, &t.FromTypes, &t.ToTypes, &t.Cardinality, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
