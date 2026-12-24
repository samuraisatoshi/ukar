package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// Compile-time interface assertions.
var (
	_ ctxdomain.SessionRepository    = (*PgSessionRepo)(nil)
	_ ctxdomain.CheckpointRepository = (*PgCheckpointRepo)(nil)
	_ ctxdomain.NoteRepository       = (*PgNoteRepo)(nil)
	_ ctxdomain.TodoRepository       = (*PgTodoRepo)(nil)
)

// ---------------------------------------------------------------------------
// PgSessionRepo
// ---------------------------------------------------------------------------

// PgSessionRepo implements SessionRepository using pgx.
type PgSessionRepo struct{ pool *pgxpool.Pool }

// NewPgSessionRepo returns a PgSessionRepo backed by pool.
func NewPgSessionRepo(pool *pgxpool.Pool) *PgSessionRepo { return &PgSessionRepo{pool: pool} }

func (r *PgSessionRepo) FindByID(ctx context.Context, id string) (ctxdomain.Session, error) {
	const q = `SELECT id, workspace_id, purpose, state, agent_name, session_type,
	            where_binding, started_at, finished_at, summary,
	            COALESCE(git_workspace_id,'')
	           FROM ctx_sessions WHERE id=$1`
	s, err := scanSession(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ctxdomain.Session{}, ctxdomain.ErrSessionNotFound
	}
	if err != nil {
		return ctxdomain.Session{}, fmt.Errorf("pg_session_repo: find_by_id id=%q: %w", id, err)
	}
	return s, nil
}


func (r *PgSessionRepo) FindActive(ctx context.Context, workspaceID string) (*ctxdomain.Session, error) {
	const q = `SELECT id, workspace_id, purpose, state, agent_name, session_type,
	            where_binding, started_at, finished_at, summary,
	            COALESCE(git_workspace_id,'')
	           FROM ctx_sessions
	           WHERE workspace_id=$1 AND state IN ('planning','wip')
	           ORDER BY started_at DESC LIMIT 1`

	s, err := scanSession(r.pool.QueryRow(ctx, q, workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("pg_session_repo: find_active ws=%q: %w", workspaceID, err)
	}
	return &s, nil
}

func (r *PgSessionRepo) List(ctx context.Context, workspaceID string) ([]ctxdomain.Session, error) {
	const q = `SELECT id, workspace_id, purpose, state, agent_name, session_type,
	            where_binding, started_at, finished_at, summary,
	            COALESCE(git_workspace_id,'')
	           FROM ctx_sessions WHERE workspace_id=$1 ORDER BY started_at DESC`

	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_session_repo: list ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []ctxdomain.Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_session_repo: scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *PgSessionRepo) Save(ctx context.Context, s ctxdomain.Session) error {
	const q = `
INSERT INTO ctx_sessions
    (id, workspace_id, purpose, state, agent_name, session_type, where_binding, started_at, finished_at, summary, git_workspace_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT (id) DO UPDATE SET
    state=EXCLUDED.state, agent_name=EXCLUDED.agent_name,
    finished_at=EXCLUDED.finished_at, summary=EXCLUDED.summary,
    git_workspace_id=EXCLUDED.git_workspace_id`
	_, err := r.pool.Exec(ctx, q,
		s.ID, s.WorkspaceID, s.Purpose, string(s.State),
		nullString(s.AgentName), string(s.SessionType), s.WhereBinding,
		s.StartedAt, s.FinishedAt, nullString(s.Summary), nullString(s.GitWorkspaceID),
	)

	if err != nil {
		return fmt.Errorf("pg_session_repo: save id=%q: %w", s.ID, err)
	}
	return nil
}

func (r *PgSessionRepo) Delete(ctx context.Context, id string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM ctx_sessions WHERE id=$1`, id)
	if err != nil {
		return fmt.Errorf("pg_session_repo: delete id=%q: %w", id, err)
	}
	return nil
}

type sessionRowScanner interface{ Scan(dest ...any) error }

func scanSession(row sessionRowScanner) (ctxdomain.Session, error) {
	var (
		id, workspaceID, purpose, state, sessionType, whereBinding string
		gitWorkspaceID                                              string
		agentName, summary                                          *string
		startedAt                                                   time.Time
		finishedAt                                                  *time.Time
	)
	err := row.Scan(&id, &workspaceID, &purpose, &state, &agentName, &sessionType,
		&whereBinding, &startedAt, &finishedAt, &summary, &gitWorkspaceID)
	if err != nil {
		return ctxdomain.Session{}, err
	}
	return ctxdomain.ReconstituteSession(
		id, workspaceID, purpose,
		ctxdomain.SessionState(state),
		derefStr(agentName),
		ctxdomain.SessionType(sessionType),
		whereBinding,
		startedAt, finishedAt,
		derefStr(summary),
		gitWorkspaceID,
	), nil
}


// ---------------------------------------------------------------------------
// PgCheckpointRepo
// ---------------------------------------------------------------------------

// PgCheckpointRepo implements CheckpointRepository using pgx.
type PgCheckpointRepo struct{ pool *pgxpool.Pool }

// NewPgCheckpointRepo returns a PgCheckpointRepo backed by pool.
func NewPgCheckpointRepo(pool *pgxpool.Pool) *PgCheckpointRepo {
	return &PgCheckpointRepo{pool: pool}
}

func (r *PgCheckpointRepo) NextSequence(ctx context.Context, sessionID string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(sequence),0)+1 FROM ctx_checkpoints WHERE session_id=$1`,
		sessionID,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("pg_checkpoint_repo: next_seq id=%q: %w", sessionID, err)
	}
	return n, nil
}

func (r *PgCheckpointRepo) Save(ctx context.Context, cp ctxdomain.Checkpoint) error {
	const q = `
INSERT INTO ctx_checkpoints
    (id, session_id, sequence, content, current_action, plan_state, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (session_id, sequence) DO UPDATE SET
    content=EXCLUDED.content,
    current_action=EXCLUDED.current_action,
    plan_state=EXCLUDED.plan_state`
	_, err := r.pool.Exec(ctx, q,
		cp.ID, cp.SessionID, cp.Sequence, cp.Content,
		nullString(cp.CurrentAction), nullString(cp.PlanState), cp.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_checkpoint_repo: save id=%q: %w", cp.ID, err)
	}
	return nil
}

func (r *PgCheckpointRepo) ListBySession(ctx context.Context, sessionID string) ([]ctxdomain.Checkpoint, error) {
	const q = `SELECT id, session_id, sequence, content, current_action, plan_state, created_at
	           FROM ctx_checkpoints WHERE session_id=$1 ORDER BY sequence ASC`
	rows, err := r.pool.Query(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("pg_checkpoint_repo: list id=%q: %w", sessionID, err)
	}
	defer rows.Close()
	var out []ctxdomain.Checkpoint
	for rows.Next() {
		var cp ctxdomain.Checkpoint
		var currentAction, planState *string
		if err := rows.Scan(&cp.ID, &cp.SessionID, &cp.Sequence, &cp.Content,
			&currentAction, &planState, &cp.CreatedAt); err != nil {
			return nil, fmt.Errorf("pg_checkpoint_repo: scan: %w", err)
		}
		cp.CurrentAction = derefStr(currentAction)
		cp.PlanState = derefStr(planState)
		out = append(out, cp)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// PgNoteRepo
// ---------------------------------------------------------------------------

// PgNoteRepo implements NoteRepository using pgx.
type PgNoteRepo struct{ pool *pgxpool.Pool }

// NewPgNoteRepo returns a PgNoteRepo backed by pool.
func NewPgNoteRepo(pool *pgxpool.Pool) *PgNoteRepo { return &PgNoteRepo{pool: pool} }

func (r *PgNoteRepo) Save(ctx context.Context, n ctxdomain.Note) error {
	tagsJSON, err := json.Marshal(n.Tags)
	if err != nil {
		return fmt.Errorf("pg_note_repo: marshal tags id=%q: %w", n.ID, err)
	}
	const q = `
INSERT INTO ctx_notes (id, workspace_id, session_id, content, type, tags, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (id) DO NOTHING`
	_, err = r.pool.Exec(ctx, q,
		n.ID, n.WorkspaceID, nullString(n.SessionID), n.Content,
		string(n.Type), tagsJSON, n.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_note_repo: save id=%q: %w", n.ID, err)
	}
	return nil
}

func (r *PgNoteRepo) Search(ctx context.Context, workspaceID, query string, opts ctxdomain.SearchOpts) ([]ctxdomain.Note, error) {
	baseQ := `SELECT id, workspace_id, COALESCE(session_id,''), content, type, tags, created_at
	          FROM ctx_notes WHERE workspace_id=$1 AND content ILIKE $2`
	args := []any{workspaceID, "%" + query + "%"}
	if opts.NoteType != nil {
		args = append(args, string(*opts.NoteType))
		baseQ += fmt.Sprintf(" AND type=$%d", len(args))
	}
	baseQ += " ORDER BY created_at DESC"

	rows, err := r.pool.Query(ctx, baseQ, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_note_repo: search ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []ctxdomain.Note
	for rows.Next() {
		var n ctxdomain.Note
		var tagsRaw []byte
		if err := rows.Scan(&n.ID, &n.WorkspaceID, &n.SessionID, &n.Content,
			(*string)(&n.Type), &tagsRaw, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("pg_note_repo: scan: %w", err)
		}
		if jsonErr := json.Unmarshal(tagsRaw, &n.Tags); jsonErr != nil {
			n.Tags = []string{}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// PgTodoRepo
// ---------------------------------------------------------------------------

// PgTodoRepo implements TodoRepository using pgx.
type PgTodoRepo struct{ pool *pgxpool.Pool }

// NewPgTodoRepo returns a PgTodoRepo backed by pool.
func NewPgTodoRepo(pool *pgxpool.Pool) *PgTodoRepo { return &PgTodoRepo{pool: pool} }

func (r *PgTodoRepo) Save(ctx context.Context, t ctxdomain.Todo) error {
	tagsJSON, err := json.Marshal(t.Tags)
	if err != nil {
		return fmt.Errorf("pg_todo_repo: marshal tags id=%q: %w", t.ID, err)
	}
	const q = `
INSERT INTO ctx_todos (id, workspace_id, session_id, content, status, priority, tags, created_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (id) DO NOTHING`
	_, err = r.pool.Exec(ctx, q,
		t.ID, t.WorkspaceID, nullString(t.SessionID), t.Content,
		string(t.Status), t.Priority, tagsJSON, t.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pg_todo_repo: save id=%q: %w", t.ID, err)
	}
	return nil
}

func (r *PgTodoRepo) List(ctx context.Context, workspaceID string, status *ctxdomain.TodoStatus) ([]ctxdomain.Todo, error) {
	q := `SELECT id, workspace_id, COALESCE(session_id,''), content, status, priority, tags, created_at
	      FROM ctx_todos WHERE workspace_id=$1`
	args := []any{workspaceID}
	if status != nil {
		args = append(args, string(*status))
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	q += " ORDER BY priority ASC, created_at ASC"

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_todo_repo: list ws=%q: %w", workspaceID, err)
	}
	defer rows.Close()
	var out []ctxdomain.Todo
	for rows.Next() {
		var t ctxdomain.Todo
		var tagsRaw []byte
		if err := rows.Scan(&t.ID, &t.WorkspaceID, &t.SessionID, &t.Content,
			(*string)(&t.Status), &t.Priority, &tagsRaw, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("pg_todo_repo: scan: %w", err)
		}
		if jsonErr := json.Unmarshal(tagsRaw, &t.Tags); jsonErr != nil {
			t.Tags = []string{}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *PgTodoRepo) Complete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE ctx_todos SET status='done' WHERE id=$1`, id)
	if err != nil {
		return fmt.Errorf("pg_todo_repo: complete id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("pg_todo_repo: todo not found id=%q", id)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Helpers (private to this file)
// ---------------------------------------------------------------------------

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
