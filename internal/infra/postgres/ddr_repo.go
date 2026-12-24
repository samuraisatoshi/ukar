package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

var _ kanban.DDRRepo = (*PgDDRRepo)(nil)

// PgDDRRepo implements kanban.DDRRepo using pgx.
type PgDDRRepo struct{ pool *pgxpool.Pool }

// NewPgDDRRepo returns a PgDDRRepo backed by pool.
func NewPgDDRRepo(pool *pgxpool.Pool) *PgDDRRepo {
	return &PgDDRRepo{pool: pool}
}

// Save upserts a DDR by ID.
func (r *PgDDRRepo) Save(ctx context.Context, d kanban.DDR) error {
	const q = `
INSERT INTO ddr
    (id, workspace_id, title, decision, alternatives_rejected,
     rationale, confidence, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (id) DO UPDATE SET
    title                 = EXCLUDED.title,
    decision              = EXCLUDED.decision,
    alternatives_rejected = EXCLUDED.alternatives_rejected,
    rationale             = EXCLUDED.rationale,
    confidence            = EXCLUDED.confidence,
    updated_at            = EXCLUDED.updated_at`

	_, err := r.pool.Exec(ctx, q,
		d.ID,
		d.WorkspaceID,
		d.Title,
		d.Decision,
		d.AlternativesRejected,
		d.Rationale,
		d.Confidence,
		d.CreatedAt,
		d.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("ddr: save %q: %w", d.ID, err)
	}
	return nil
}

// Get returns a DDR by id and workspaceID, or kanban.ErrNotFound if absent.
func (r *PgDDRRepo) Get(ctx context.Context, id, workspaceID string) (kanban.DDR, error) {
	const q = `
SELECT id, workspace_id, title, decision, alternatives_rejected,
       rationale, confidence, created_at, updated_at
FROM ddr
WHERE id = $1 AND workspace_id = $2`

	row := r.pool.QueryRow(ctx, q, id, workspaceID)
	d, err := scanDDR(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return kanban.DDR{}, kanban.ErrNotFound
	}
	if err != nil {
		return kanban.DDR{}, fmt.Errorf("ddr: get %q: %w", id, err)
	}
	return d, nil
}

// List returns all DDRs for a workspace ordered by created_at DESC.
func (r *PgDDRRepo) List(ctx context.Context, workspaceID string) ([]kanban.DDR, error) {
	const q = `
SELECT id, workspace_id, title, decision, alternatives_rejected,
       rationale, confidence, created_at, updated_at
FROM ddr
WHERE workspace_id = $1
ORDER BY created_at DESC`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("ddr: list workspace %q: %w", workspaceID, err)
	}
	defer rows.Close()

	var out []kanban.DDR
	for rows.Next() {
		d, err := scanDDR(rows)
		if err != nil {
			return nil, fmt.Errorf("ddr: scan: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ── helpers ───────────────────────────────────────────────────────────────────

func scanDDR(row pgxScanner) (kanban.DDR, error) {
	var d kanban.DDR
	err := row.Scan(
		&d.ID, &d.WorkspaceID, &d.Title, &d.Decision,
		&d.AlternativesRejected, &d.Rationale, &d.Confidence,
		&d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}
