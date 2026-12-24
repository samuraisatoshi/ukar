package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// ── compile-time interface assertions ─────────────────────────────────────────

var _ envsnap.EnvConfigRepo   = (*PgEnvConfigRepo)(nil)
var _ envsnap.EnvSnapshotRepo = (*PgEnvSnapshotRepo)(nil)

// ── EnvConfig repo ────────────────────────────────────────────────────────────

// PgEnvConfigRepo implements EnvConfigRepo using pgx.
type PgEnvConfigRepo struct{ pool *pgxpool.Pool }

// NewPgEnvConfigRepo returns a PgEnvConfigRepo backed by pool.
func NewPgEnvConfigRepo(pool *pgxpool.Pool) *PgEnvConfigRepo {
	return &PgEnvConfigRepo{pool: pool}
}

// Save inserts a new EnvConfig. On workspace_id+name conflict is silently skipped
// (callers detect already_existed via FindByName).
func (r *PgEnvConfigRepo) Save(ctx context.Context, cfg envsnap.EnvConfig) error {
	const q = `
INSERT INTO env_configs (id, workspace_id, name, status, baseline_hash, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (workspace_id, name) DO NOTHING`

	_, err := r.pool.Exec(ctx, q,
		string(cfg.ID()),
		cfg.WorkspaceID(),
		cfg.Name(),
		string(cfg.Status()),
		envConfigBaselineArg(cfg),
		cfg.CreatedAt(),
		cfg.UpdatedAt(),
	)
	if err != nil {
		return fmt.Errorf("envconfig: save %q: %w", cfg.ID(), err)
	}
	return nil
}

// FindByID retrieves an EnvConfig by id scoped to workspaceID.
func (r *PgEnvConfigRepo) FindByID(ctx context.Context, id envsnap.EnvConfigID, workspaceID string) (envsnap.EnvConfig, error) {
	const q = `
SELECT id, workspace_id, name, status, baseline_hash, created_at, updated_at, deleted_at
FROM env_configs
WHERE id = $1 AND workspace_id = $2`

	row := r.pool.QueryRow(ctx, q, string(id), workspaceID)
	return scanEnvConfig(row)
}

// FindByName retrieves an EnvConfig by name scoped to workspaceID.
func (r *PgEnvConfigRepo) FindByName(ctx context.Context, name, workspaceID string) (envsnap.EnvConfig, error) {
	const q = `
SELECT id, workspace_id, name, status, baseline_hash, created_at, updated_at, deleted_at
FROM env_configs
WHERE name = $1 AND workspace_id = $2`

	row := r.pool.QueryRow(ctx, q, name, workspaceID)
	return scanEnvConfig(row)
}

// ListByWorkspace returns all EnvConfigs in workspaceID; deleted are excluded unless includeDeleted.
func (r *PgEnvConfigRepo) ListByWorkspace(ctx context.Context, workspaceID string, includeDeleted bool) ([]envsnap.EnvConfig, error) {
	q := `
SELECT id, workspace_id, name, status, baseline_hash, created_at, updated_at, deleted_at
FROM env_configs
WHERE workspace_id = $1`
	if !includeDeleted {
		q += ` AND status = 'active'`
	}
	q += ` ORDER BY created_at ASC`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("envconfig: list workspace %q: %w", workspaceID, err)
	}
	defer rows.Close()

	var out []envsnap.EnvConfig
	for rows.Next() {
		cfg, scanErr := scanEnvConfig(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}

// Update persists mutable fields of an EnvConfig (baseline_hash, status, updated_at, deleted_at).
func (r *PgEnvConfigRepo) Update(ctx context.Context, cfg envsnap.EnvConfig) error {
	const q = `
UPDATE env_configs
SET baseline_hash = $2,
    status        = $3,
    updated_at    = $4,
    deleted_at    = $5
WHERE id = $1`

	ct, err := r.pool.Exec(ctx, q,
		string(cfg.ID()),
		envConfigBaselineArg(cfg),
		string(cfg.Status()),
		cfg.UpdatedAt(),
		cfg.DeletedAt(),
	)
	if err != nil {
		return fmt.Errorf("envconfig: update %q: %w", cfg.ID(), err)
	}
	if ct.RowsAffected() == 0 {
		return envsnap.ErrConfigNotFound
	}
	return nil
}

// scanEnvConfig scans a single row (QueryRow or rows.Next) into an EnvConfig.
func scanEnvConfig(row interface{ Scan(...any) error }) (envsnap.EnvConfig, error) {
	var (
		id, workspaceID, name, status string
		baselineHash                  *string
		createdAt, updatedAt          time.Time
		deletedAt                     *time.Time
	)
	if err := row.Scan(&id, &workspaceID, &name, &status, &baselineHash,
		&createdAt, &updatedAt, &deletedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return envsnap.EnvConfig{}, envsnap.ErrConfigNotFound
		}
		return envsnap.EnvConfig{}, fmt.Errorf("envconfig: scan: %w", err)
	}

	var bh *envsnap.SnapshotHash
	if baselineHash != nil {
		h := envsnap.SnapshotHash(*baselineHash)
		bh = &h
	}
	return envsnap.RehydrateEnvConfig(
		envsnap.EnvConfigID(id),
		workspaceID,
		name,
		bh,
		envsnap.ConfigStatus(status),
		createdAt,
		updatedAt,
		deletedAt,
	), nil
}

// envConfigBaselineArg extracts the nullable baseline hash for SQL binding.
func envConfigBaselineArg(cfg envsnap.EnvConfig) *string {
	bh := cfg.BaselineSnapshotID()
	if bh == nil {
		return nil
	}
	s := string(*bh)
	return &s
}

// ── EnvSnapshot repo ──────────────────────────────────────────────────────────

// PgEnvSnapshotRepo implements EnvSnapshotRepo using pgx.
// It is append-only; no Update or Delete methods are exposed.
type PgEnvSnapshotRepo struct{ pool *pgxpool.Pool }

// NewPgEnvSnapshotRepo returns a PgEnvSnapshotRepo backed by pool.
func NewPgEnvSnapshotRepo(pool *pgxpool.Pool) *PgEnvSnapshotRepo {
	return &PgEnvSnapshotRepo{pool: pool}
}

// Append inserts a new EnvSnapshot and returns the Postgres-assigned seq.
// Returns ErrSnapshotAlreadyExists when the hash already exists for this config.
func (r *PgEnvSnapshotRepo) Append(ctx context.Context, snap envsnap.EnvSnapshot) (int64, error) {
	entriesJSON, err := entriesToJSON(snap.Entries())
	if err != nil {
		return 0, fmt.Errorf("envsnapshot: marshal entries: %w", err)
	}

	const q = `
INSERT INTO env_snapshots (hash, env_config_id, entries, created_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (hash) DO NOTHING
RETURNING seq`

	var seq int64
	scanErr := r.pool.QueryRow(ctx, q,
		string(snap.Hash()),
		string(snap.EnvConfigID()),
		entriesJSON,
		snap.CreatedAt(),
	).Scan(&seq)
	if errors.Is(scanErr, pgx.ErrNoRows) {
		return 0, envsnap.ErrSnapshotAlreadyExists
	}
	if scanErr != nil {
		return 0, fmt.Errorf("envsnapshot: append %q: %w", snap.Hash(), scanErr)
	}
	return seq, nil
}

// FindByHash retrieves a snapshot by hash+configID.
func (r *PgEnvSnapshotRepo) FindByHash(ctx context.Context, hash envsnap.SnapshotHash, configID envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	const q = `
SELECT hash, env_config_id, seq, entries, created_at
FROM env_snapshots
WHERE hash = $1 AND env_config_id = $2`

	return scanEnvSnapshot(r.pool.QueryRow(ctx, q, string(hash), string(configID)))
}

// FindLatest returns the snapshot with the highest seq for configID.
func (r *PgEnvSnapshotRepo) FindLatest(ctx context.Context, configID envsnap.EnvConfigID) (envsnap.EnvSnapshot, error) {
	const q = `
SELECT hash, env_config_id, seq, entries, created_at
FROM env_snapshots
WHERE env_config_id = $1
ORDER BY seq DESC
LIMIT 1`

	return scanEnvSnapshot(r.pool.QueryRow(ctx, q, string(configID)))
}

// ListByConfig returns snapshots in descending seq order with cursor pagination.
// limit is clamped to [1, 200]; cursor=nil starts from the latest.
func (r *PgEnvSnapshotRepo) ListByConfig(
	ctx context.Context,
	configID envsnap.EnvConfigID,
	limit int,
	cursor *envsnap.SnapshotCursor,
) ([]envsnap.EnvSnapshot, *envsnap.SnapshotCursor, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	fetch := limit + 1 // fetch one extra to detect next page

	var (
		rows pgx.Rows
		err  error
	)
	if cursor == nil {
		const q = `
SELECT hash, env_config_id, seq, entries, created_at
FROM env_snapshots
WHERE env_config_id = $1
ORDER BY seq DESC
LIMIT $2`
		rows, err = r.pool.Query(ctx, q, string(configID), fetch)
	} else {
		const q = `
SELECT hash, env_config_id, seq, entries, created_at
FROM env_snapshots
WHERE env_config_id = $1 AND seq < $2
ORDER BY seq DESC
LIMIT $3`
		rows, err = r.pool.Query(ctx, q, string(configID), cursor.Seq, fetch)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("envsnapshot: list config %q: %w", configID, err)
	}
	defer rows.Close()

	var snaps []envsnap.EnvSnapshot
	for rows.Next() {
		s, scanErr := scanEnvSnapshot(rows)
		if scanErr != nil {
			return nil, nil, scanErr
		}
		snaps = append(snaps, s)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}

	var nextCursor *envsnap.SnapshotCursor
	if len(snaps) > limit {
		last := snaps[limit-1]
		nextCursor = &envsnap.SnapshotCursor{Seq: last.Seq(), Hash: last.Hash()}
		snaps = snaps[:limit]
	}
	return snaps, nextCursor, nil
}

// scanEnvSnapshot scans a single row into an EnvSnapshot.
func scanEnvSnapshot(row interface{ Scan(...any) error }) (envsnap.EnvSnapshot, error) {
	var (
		hash, configID string
		seq            int64
		entriesRaw     []byte
		createdAt      time.Time
	)
	if err := row.Scan(&hash, &configID, &seq, &entriesRaw, &createdAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return envsnap.EnvSnapshot{}, envsnap.ErrSnapshotNotFound
		}
		return envsnap.EnvSnapshot{}, fmt.Errorf("envsnapshot: scan: %w", err)
	}

	entries, err := jsonToEntries(entriesRaw)
	if err != nil {
		return envsnap.EnvSnapshot{}, fmt.Errorf("envsnapshot: unmarshal entries: %w", err)
	}
	return envsnap.RehydrateEnvSnapshot(
		envsnap.SnapshotHash(hash),
		envsnap.EnvConfigID(configID),
		seq,
		entries,
		createdAt,
	), nil
}

// ── JSONB entry serialization ─────────────────────────────────────────────────

type entryJSON struct {
	Key       string `json:"k"`
	Value     string `json:"v"`
	Sensitive bool   `json:"s"`
}

func entriesToJSON(entries []envsnap.EnvEntry) ([]byte, error) {
	rows := make([]entryJSON, len(entries))
	for i, e := range entries {
		rows[i] = entryJSON{Key: string(e.Key()), Value: e.Value(), Sensitive: e.Sensitive()}
	}
	return json.Marshal(rows)
}

func jsonToEntries(raw []byte) ([]envsnap.EnvEntry, error) {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "[]" {
		return []envsnap.EnvEntry{}, nil
	}
	var rows []entryJSON
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	entries := make([]envsnap.EnvEntry, 0, len(rows))
	for _, r := range rows {
		e, err := envsnap.NewEnvEntry(envsnap.EnvKey(r.Key), r.Value, r.Sensitive)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}
