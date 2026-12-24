package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)


// uqEpicsOneInProgress is the partial unique index (migration 0027) that
// enforces governance rule G-1 — at most one in_progress epic per workspace.
const uqEpicsOneInProgress = "uq_kb_epics_one_in_progress"

// pgUniqueViolation is the SQLSTATE code Postgres raises on a unique
// constraint/index violation (class 23 — integrity constraint violation).
const pgUniqueViolation = "23505"

// Compile-time assertion — PgEpicRepo satisfies the EpicRepo port.
var _ kanban.EpicRepo = (*PgEpicRepo)(nil)

// PgEpicRepo is the pgx/v5 adapter for the EpicRepo port, scoped to a single
// workspace. All SQL is fully parameterised (OWASP).
type PgEpicRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgEpicRepo returns an epic repo bound to workspaceID and backed by pool.
func NewPgEpicRepo(pool *pgxpool.Pool, workspaceID string) *PgEpicRepo {
	return &PgEpicRepo{pool: pool, workspaceID: workspaceID}
}

const epicColumns = `id, title, description, status, priority, release_tag,
	created_at, started_at, approved_at, metadata`

// SaveEpic upserts the epic by ID (idempotent), stamping the repo workspace.
func (r *PgEpicRepo) SaveEpic(ctx context.Context, e kanban.Epic) error {
	meta, err := marshalMeta(e.Metadata)
	if err != nil {
		return fmt.Errorf("pg_epic_repo: marshal metadata id=%q: %w", e.ID, err)
	}
	const q = `
INSERT INTO kb_epics
    (id, workspace_id, title, description, status, priority, release_tag,
     created_at, started_at, approved_at, metadata)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT (id, workspace_id) DO UPDATE SET
    title=EXCLUDED.title, description=EXCLUDED.description, status=EXCLUDED.status,
    priority=EXCLUDED.priority, release_tag=EXCLUDED.release_tag,
    started_at=EXCLUDED.started_at, approved_at=EXCLUDED.approved_at,
    metadata=EXCLUDED.metadata`
	if _, err := r.pool.Exec(ctx, q,
		e.ID, r.workspaceID, e.Title, e.Description, string(e.Status),
		string(e.Priority), e.ReleaseTag,
		e.CreatedAt, nullTime(e.StartedAt), nullTime(e.ApprovedAt), meta,
	); err != nil {
		// A collision on the partial unique index means another epic is already
		// in_progress for this workspace (G-1). Surface the governance sentinel
		// so racing Starts that slipped past the count-then-save check fail the
		// same way as the application-layer guard.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) &&
			pgErr.Code == pgUniqueViolation &&
			pgErr.ConstraintName == uqEpicsOneInProgress {
			return kanban.ErrEpicInProgress
		}
		return fmt.Errorf("pg_epic_repo: save id=%q: %w", e.ID, err)
	}
	return nil
}

// GetEpic returns the epic by ID or kanban.ErrNotFound.
func (r *PgEpicRepo) GetEpic(ctx context.Context, id string) (kanban.Epic, error) {
	q := `SELECT ` + epicColumns + ` FROM kb_epics WHERE workspace_id=$1 AND id=$2`
	e, err := scanEpic(r.pool.QueryRow(ctx, q, r.workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return kanban.Epic{}, kanban.ErrNotFound
	}
	if err != nil {
		return kanban.Epic{}, fmt.Errorf("pg_epic_repo: get id=%q: %w", id, err)
	}
	return e, nil
}

// ListEpics returns all epics for the workspace ordered by creation time.
func (r *PgEpicRepo) ListEpics(ctx context.Context) ([]kanban.Epic, error) {
	q := `SELECT ` + epicColumns + ` FROM kb_epics WHERE workspace_id=$1 ORDER BY created_at`
	rows, err := r.pool.Query(ctx, q, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_epic_repo: list: %w", err)
	}
	defer rows.Close()
	out := make([]kanban.Epic, 0)
	for rows.Next() {
		e, err := scanEpic(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_epic_repo: scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountByStatus counts epics in the given status for the workspace. Used by the
// application layer to enforce the single-in_progress invariant (G-1).
func (r *PgEpicRepo) CountByStatus(ctx context.Context, status kanban.EpicStatus) (int, error) {
	const q = `SELECT COUNT(*) FROM kb_epics WHERE workspace_id=$1 AND status=$2`
	var n int
	if err := r.pool.QueryRow(ctx, q, r.workspaceID, string(status)).Scan(&n); err != nil {
		return 0, fmt.Errorf("pg_epic_repo: count_by_status %q: %w", status, err)
	}
	return n, nil
}

// DeleteEpic removes the epic by ID for the workspace. Returns
// kanban.ErrNotFound when no row is deleted.
func (r *PgEpicRepo) DeleteEpic(ctx context.Context, id string) error {
	const q = `DELETE FROM kb_epics WHERE workspace_id=$1 AND id=$2`
	tag, err := r.pool.Exec(ctx, q, r.workspaceID, id)
	if err != nil {
		return fmt.Errorf("pg_epic_repo: delete id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kanban.ErrNotFound
	}
	return nil
}

func scanEpic(s rowScanner) (kanban.Epic, error) {
	var (
		e                     kanban.Epic
		status, priority      string
		startedAt, approvedAt *time.Time
		metaRaw               []byte
	)
	if err := s.Scan(&e.ID, &e.Title, &e.Description, &status, &priority,
		&e.ReleaseTag, &e.CreatedAt, &startedAt, &approvedAt, &metaRaw); err != nil {
		return kanban.Epic{}, err
	}
	e.Status = kanban.EpicStatus(status)
	e.Priority = kanban.Priority(priority)
	if startedAt != nil {
		e.StartedAt = *startedAt
	}
	if approvedAt != nil {
		e.ApprovedAt = *approvedAt
	}
	e.Metadata = unmarshalMeta(metaRaw)
	return e, nil
}
