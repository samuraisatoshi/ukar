package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A2ABindingRecord persists one scoped remote mcp_api_key A2A ownership binding.
type A2ABindingRecord struct {
	Scope        string
	WSLower      string
	SubjectLower string
	KeyID        string
}

// PgA2ABindingRepo persists A2A API-key bindings in PostgreSQL (ADR-017).
type PgA2ABindingRepo struct {
	pool *pgxpool.Pool
}

// NewPgA2ABindingRepo constructs a repository backed by pool.
func NewPgA2ABindingRepo(pool *pgxpool.Pool) *PgA2ABindingRepo {
	return &PgA2ABindingRepo{pool: pool}
}

// Save upserts one binding row.
func (r *PgA2ABindingRepo) Save(ctx context.Context, scope, wsLower, subjectLower, keyID string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO a2a_apikey_bindings (scope, ws_lower, subject_lower, key_id, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (scope, ws_lower, subject_lower)
		DO UPDATE SET key_id = EXCLUDED.key_id, updated_at = now()
	`, scope, wsLower, subjectLower, keyID)
	return err
}

// LoadAll returns all persisted bindings for hydration at boot.
func (r *PgA2ABindingRepo) LoadAll(ctx context.Context) ([]A2ABindingRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT scope, ws_lower, subject_lower, key_id FROM a2a_apikey_bindings
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []A2ABindingRecord
	for rows.Next() {
		var rec A2ABindingRecord
		if err := rows.Scan(&rec.Scope, &rec.WSLower, &rec.SubjectLower, &rec.KeyID); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeleteByKey removes all bindings owned by keyID (revocation/rotation cleanup).
func (r *PgA2ABindingRepo) DeleteByKey(ctx context.Context, keyID string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM a2a_apikey_bindings WHERE key_id = $1`, keyID)
	return err
}
