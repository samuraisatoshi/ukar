package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// iacConfigCols is the shared column list for ConfigKey reads (EP-117 adds the
// ownership markers owner_workspace_id, platform_owned, consumers).
const iacConfigCols = `name, env, value, secret, description, owner, justification, owner_workspace_id, platform_owned, consumers`

// Compile-time assertion — PgIaCConfigRepo must satisfy the ConfigRepo port.
var _ iac.ConfigRepo = (*PgIaCConfigRepo)(nil)

// PgIaCConfigRepo is the pgx/v5 adapter for iac.ConfigRepo backed by the
// iac_config table. It is scoped to a single workspace supplied at construction.
//
// All SQL is fully parameterised (no user-data string concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgIaCConfigRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgIaCConfigRepo returns a config repo bound to workspaceID backed by pool.
// The caller owns the pool lifetime.
func NewPgIaCConfigRepo(pool *pgxpool.Pool, workspaceID string) *PgIaCConfigRepo {
	return &PgIaCConfigRepo{pool: pool, workspaceID: workspaceID}
}

// ---------------------------------------------------------------------------
// ConfigRepo
// ---------------------------------------------------------------------------

// Get returns the ConfigKey identified by name and env, or iac.ErrNotFound.
func (r *PgIaCConfigRepo) Get(ctx context.Context, name string, env iac.ConfigEnv) (iac.ConfigKey, error) {
	q := `
SELECT ` + iacConfigCols + `
FROM   iac_config
WHERE  workspace_id=$1 AND name=$2 AND env=$3`

	k, err := scanConfigKey(r.pool.QueryRow(ctx, q, r.workspaceID, name, string(env)))
	if errors.Is(err, pgx.ErrNoRows) {
		return iac.ConfigKey{}, iac.ErrNotFound
	}
	if err != nil {
		return iac.ConfigKey{}, fmt.Errorf("pg_iac_config_repo: get name=%q env=%q: %w", name, env, err)
	}
	return k, nil
}

// List returns all ConfigKeys for the given environment, ordered by name.
func (r *PgIaCConfigRepo) List(ctx context.Context, env iac.ConfigEnv) ([]iac.ConfigKey, error) {
	q := `
SELECT ` + iacConfigCols + `
FROM   iac_config
WHERE  workspace_id=$1 AND env=$2
ORDER  BY name`

	rows, err := r.pool.Query(ctx, q, r.workspaceID, string(env))
	if err != nil {
		return nil, fmt.Errorf("pg_iac_config_repo: list env=%q: %w", env, err)
	}
	defer rows.Close()

	out := make([]iac.ConfigKey, 0)
	for rows.Next() {
		k, err := scanConfigKey(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_iac_config_repo: scan env=%q: %w", env, err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Upsert creates or updates a ConfigKey (idempotent, keyed by workspace+Name+Env).
func (r *PgIaCConfigRepo) Upsert(ctx context.Context, key iac.ConfigKey) error {
	const q = `
INSERT INTO iac_config (workspace_id, name, env, value, secret, description, owner, justification, owner_workspace_id, platform_owned, consumers, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (workspace_id, name, env) DO UPDATE SET
    value              = EXCLUDED.value,
    secret             = EXCLUDED.secret,
    description        = EXCLUDED.description,
    owner              = EXCLUDED.owner,
    justification      = EXCLUDED.justification,
    owner_workspace_id = EXCLUDED.owner_workspace_id,
    platform_owned     = EXCLUDED.platform_owned,
    consumers          = EXCLUDED.consumers,
    updated_at         = EXCLUDED.updated_at`

	consumers, err := marshalConsumers(key.Consumers)
	if err != nil {
		return fmt.Errorf("pg_iac_config_repo: upsert name=%q env=%q: %w", key.Name, key.Env, err)
	}
	if _, err := r.pool.Exec(ctx, q,
		r.workspaceID, key.Name, string(key.Env), key.Value, key.Secret,
		key.Description, key.Owner, key.Justification,
		key.OwnerWorkspaceID, key.PlatformOwned, consumers, time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("pg_iac_config_repo: upsert name=%q env=%q: %w", key.Name, key.Env, err)
	}
	return nil
}

// Delete removes the ConfigKey identified by name and env.
// Deleting a non-existent key is a no-op (not an error).
func (r *PgIaCConfigRepo) Delete(ctx context.Context, name string, env iac.ConfigEnv) error {
	const q = `DELETE FROM iac_config WHERE workspace_id=$1 AND name=$2 AND env=$3`
	if _, err := r.pool.Exec(ctx, q, r.workspaceID, name, string(env)); err != nil {
		return fmt.Errorf("pg_iac_config_repo: delete name=%q env=%q: %w", name, env, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// scanConfigKey reads one ConfigKey row from a pgx row scanner.
func scanConfigKey(s rowScanner) (iac.ConfigKey, error) {
	var (
		name, env, value                  string
		description, owner, justification string
		ownerWorkspaceID                  string
		secret, platformOwned             bool
		consumersRaw                      []byte
	)
	if err := s.Scan(&name, &env, &value, &secret, &description, &owner, &justification,
		&ownerWorkspaceID, &platformOwned, &consumersRaw); err != nil {
		return iac.ConfigKey{}, err
	}
	return iac.ConfigKey{
		Name:          name,
		Env:           iac.ConfigEnv(env),
		Value:         value,
		Secret:        secret,
		Description:   description,
		Owner:         owner,
		Justification: justification,
		Ownership: shared.Ownership{
			OwnerWorkspaceID: ownerWorkspaceID,
			PlatformOwned:    platformOwned,
			Consumers:        unmarshalConsumers(consumersRaw),
		},
	}, nil
}

// marshalConsumers serialises a consumer list to a JSONB value ("[]" when empty).
func marshalConsumers(consumers []string) ([]byte, error) {
	if len(consumers) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(consumers)
}

// unmarshalConsumers deserialises a JSONB consumer list; nil/empty → nil slice.
func unmarshalConsumers(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}
