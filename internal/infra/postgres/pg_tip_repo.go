package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// Compile-time assertion: PgTipRepo must satisfy the port.
var _ tip.TipRepository = (*PgTipRepo)(nil)

// PgTipRepo is the pgx/v5 adapter for tip.TipRepository. It is scoped to a
// single workspace supplied at construction.
//
// All SQL is fully parameterised (no user-data concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgTipRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgTipRepo returns a TipRepository backed by pool and bound to workspaceID.
// The caller owns the pool lifetime.
func NewPgTipRepo(pool *pgxpool.Pool, workspaceID string) *PgTipRepo {
	return &PgTipRepo{pool: pool, workspaceID: workspaceID}
}

const tipColumns = `id, workspace_id, content, category, created_at`

// ---------------------------------------------------------------------------
// TipRepository — Add
// ---------------------------------------------------------------------------

// Add inserts a Tip row. On (workspace_id, content_hash) conflict the INSERT
// is silently skipped (DO NOTHING) and the existing row is returned, preserving
// idempotency for callers that may submit the same tip more than once.
func (r *PgTipRepo) Add(ctx context.Context, t tip.Tip) (tip.Tip, error) {
	const q = `
INSERT INTO workspace_tips (id, workspace_id, content, category)
VALUES ($1, $2, $3, $4)
ON CONFLICT (workspace_id, content_hash) DO NOTHING`

	tag, err := r.pool.Exec(ctx, q, t.ID, t.WorkspaceID, t.Content, string(t.Category))
	if err != nil {
		return tip.Tip{}, fmt.Errorf("pg_tip_repo: add id=%q: %w", t.ID, err)
	}

	if tag.RowsAffected() > 0 {
		// Happy path: row was inserted; return the caller-supplied aggregate.
		return t, nil
	}

	// Duplicate: fetch the existing row by (workspace_id, content_hash).
	hash := t.ContentHash()
	const sel = `SELECT ` + tipColumns + `
FROM workspace_tips
WHERE workspace_id=$1 AND content_hash=$2`

	existing, err := scanTip(r.pool.QueryRow(ctx, sel, t.WorkspaceID, hash))
	if errors.Is(err, pgx.ErrNoRows) {
		// Race: another session deleted between our INSERT and SELECT — surface
		// the original aggregate so the caller is not blocked.
		return t, nil
	}
	if err != nil {
		return tip.Tip{}, fmt.Errorf("pg_tip_repo: add fetch existing wsID=%q hash=%q: %w", t.WorkspaceID, hash, err)
	}
	return existing, nil
}

// ---------------------------------------------------------------------------
// TipRepository — List
// ---------------------------------------------------------------------------

// List returns tips for workspaceID, optionally filtered by category.
func (r *PgTipRepo) List(ctx context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error) {
	q := `SELECT ` + tipColumns + ` FROM workspace_tips WHERE workspace_id=$1`
	args := []any{workspaceID}
	if category != "" {
		args = append(args, string(category))
		q += fmt.Sprintf(" AND category=$%d", len(args))
	}
	q += " ORDER BY created_at DESC"
	return r.queryTips(ctx, q, args...)
}

// ---------------------------------------------------------------------------
// TipRepository — Update
// ---------------------------------------------------------------------------

// Update replaces content/category for a tip, scoped by (id, workspace_id) so a tip
// cannot be edited across workspaces. created_at is untouched; content_hash (GENERATED)
// recomputes automatically. A collision with another tip's content in the workspace
// trips the UNIQUE(workspace_id, content_hash) constraint → ErrDuplicateContent.
func (r *PgTipRepo) Update(ctx context.Context, t tip.Tip) error {
	const q = `UPDATE workspace_tips SET content=$2, category=$3 WHERE id=$1 AND workspace_id=$4`
	tag, err := r.pool.Exec(ctx, q, t.ID, t.Content, string(t.Category), t.WorkspaceID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return tip.ErrDuplicateContent
		}
		return fmt.Errorf("pg_tip_repo: update id=%q: %w", t.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return tip.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// TipRepository — Delete
// ---------------------------------------------------------------------------

// Delete removes the tip by ID. A missing row is silently ignored.
func (r *PgTipRepo) Delete(ctx context.Context, tipID string) error {
	const q = `DELETE FROM workspace_tips WHERE id=$1`
	if _, err := r.pool.Exec(ctx, q, tipID); err != nil {
		return fmt.Errorf("pg_tip_repo: delete id=%q: %w", tipID, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// TipRepository — GetUnindexed
// ---------------------------------------------------------------------------

// GetUnindexed returns up to limit tips for workspaceID that have not yet been
// sent to the RAG index (rag_indexed_at IS NULL).
func (r *PgTipRepo) GetUnindexed(ctx context.Context, workspaceID string, limit int) ([]tip.Tip, error) {
	const q = `SELECT ` + tipColumns + `
FROM workspace_tips
WHERE workspace_id=$1 AND rag_indexed_at IS NULL
ORDER BY created_at ASC
LIMIT $2`
	return r.queryTips(ctx, q, workspaceID, limit)
}

// ---------------------------------------------------------------------------
// TipRepository — MarkRAGIndexed
// ---------------------------------------------------------------------------

// MarkRAGIndexed stamps rag_indexed_at for tipID.
func (r *PgTipRepo) MarkRAGIndexed(ctx context.Context, tipID string, indexedAt time.Time) error {
	const q = `UPDATE workspace_tips SET rag_indexed_at=$2 WHERE id=$1`
	tag, err := r.pool.Exec(ctx, q, tipID, indexedAt)
	if err != nil {
		return fmt.Errorf("pg_tip_repo: mark_rag_indexed id=%q: %w", tipID, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("pg_tip_repo: mark_rag_indexed id=%q: not found", tipID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// internal helpers
// ---------------------------------------------------------------------------

func (r *PgTipRepo) queryTips(ctx context.Context, sql string, args ...any) ([]tip.Tip, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_tip_repo: query: %w", err)
	}
	defer rows.Close()
	out := make([]tip.Tip, 0)
	for rows.Next() {
		t, err := scanTip(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_tip_repo: scan: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_tip_repo: rows err: %w", err)
	}
	return out, nil
}

// scanTip reads one workspace_tips row from a rowScanner (pgx.Row or pgx.Rows).
func scanTip(s rowScanner) (tip.Tip, error) {
	var (
		t        tip.Tip
		category string
	)
	if err := s.Scan(&t.ID, &t.WorkspaceID, &t.Content, &category, &t.CreatedAt); err != nil {
		return tip.Tip{}, err
	}
	t.Category = tip.Category(category)
	return t, nil
}
