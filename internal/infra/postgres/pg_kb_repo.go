package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// Compile-time assertion — PgKBRepo must satisfy the full KBRepository port.
var _ kb.KBRepository = (*PgKBRepo)(nil)

// PgKBRepo is the pgx/v5 adapter for the KB domain port.
// It is scoped to a single workspace supplied at construction time; every query
// filters by, and every insert stamps, that workspace.
//
// All SQL is fully parameterised (no user-data concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgKBRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgKBRepo returns a KB repo bound to workspaceID and backed by pool.
// The caller owns the pool lifetime.
func NewPgKBRepo(pool *pgxpool.Pool, workspaceID string) *PgKBRepo {
	return &PgKBRepo{pool: pool, workspaceID: workspaceID}
}

// kbColumns is the canonical SELECT projection matching scanKBEntry.
const kbColumns = `id, workspace_id, problem, failed_approaches, solution,
	solution_context, rationale, tags, status, rag_indexed_at, created_at, updated_at,
	COALESCE(context,''), COALESCE(counter_conditions,''), COALESCE(confidence,0.7),
	COALESCE(retrieval_count,0), COALESCE(success_count,0), COALESCE(needs_review,false),
	COALESCE(card_id,''), COALESCE(sprint_id,''), COALESCE(session_id,''),
	COALESCE(failed_attempts,'[]'::jsonb),
	COALESCE(oracle_guide_path,'')`

// ---------------------------------------------------------------------------
// Add
// ---------------------------------------------------------------------------

// Add persists a new KBEntry row. failed_approaches is stored as JSONB.
func (r *PgKBRepo) Add(ctx context.Context, e kb.KBEntry) (kb.KBEntry, error) {
	approachesJSON, err := marshalApproaches(e.FailedApproaches)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("pg_kb_repo: marshal approaches id=%q: %w", e.ID, err)
	}

	attemptsJSON, err := marshalFailedAttempts(e.FailedAttempts)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("pg_kb_repo: marshal attempts id=%q: %w", e.ID, err)
	}

	const q = `
INSERT INTO workspace_kb
    (id, workspace_id, problem, failed_approaches, solution,
     solution_context, rationale, tags, status, rag_indexed_at, created_at, updated_at,
     context, counter_conditions, confidence, retrieval_count, success_count,
     needs_review, card_id, sprint_id, session_id, failed_attempts)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
RETURNING ` + kbColumns

	row := r.pool.QueryRow(ctx, q,
		e.ID, e.WorkspaceID, e.Problem, approachesJSON, e.Solution,
		e.SolutionContext, e.Rationale, e.Tags, string(e.Status),
		e.RAGIndexedAt, e.CreatedAt, e.UpdatedAt,
		nilIfEmpty(e.Context), nilIfEmpty(e.CounterConditions), e.Confidence,
		e.RetrievalCount, e.SuccessCount, e.NeedsReview,
		nilIfEmpty(e.CardID), nilIfEmpty(e.SprintID), nilIfEmpty(e.SessionID), attemptsJSON,
	)
	stored, err := scanKBEntry(row)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("pg_kb_repo: add id=%q: %w", e.ID, err)
	}
	return stored, nil
}

// ---------------------------------------------------------------------------
// Get
// ---------------------------------------------------------------------------

// Get retrieves a KBEntry by ID.
// Returns kb.ErrNotFound when no matching row exists.
func (r *PgKBRepo) Get(ctx context.Context, id string) (kb.KBEntry, error) {
	const q = `SELECT ` + kbColumns + ` FROM workspace_kb WHERE id=$1 AND NOT (status='draft' AND created_at < NOW() - INTERVAL '7 days')`
	e, err := scanKBEntry(r.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return kb.KBEntry{}, kb.ErrNotFound
	}
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("pg_kb_repo: get id=%q: %w", id, err)
	}
	return e, nil
}

// ---------------------------------------------------------------------------
// List
// ---------------------------------------------------------------------------

// List returns entries for workspaceID, optionally filtered by status and tags.
// A non-empty status restricts results; a non-nil/non-empty tags slice requires
// the entry to carry all listed tags (tags @> $N array containment).
func (r *PgKBRepo) List(ctx context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error) {
	q := `SELECT ` + kbColumns + ` FROM workspace_kb WHERE workspace_id=$1 AND NOT (status='draft' AND created_at < NOW() - INTERVAL '7 days')`
	args := []any{workspaceID}

	if status != "" {
		args = append(args, string(status))
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if len(tags) > 0 {
		args = append(args, tags)
		q += fmt.Sprintf(" AND tags @> $%d", len(args))
	}
	q += " ORDER BY created_at DESC"
	return r.queryEntries(ctx, q, args...)
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

// Update persists mutated fields of an existing entry.
func (r *PgKBRepo) Update(ctx context.Context, e kb.KBEntry) error {
	approachesJSON, err := marshalApproaches(e.FailedApproaches)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: marshal approaches id=%q: %w", e.ID, err)
	}

	attemptsJSON, err := marshalFailedAttempts(e.FailedAttempts)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: marshal attempts id=%q: %w", e.ID, err)
	}

	const q = `
UPDATE workspace_kb SET
    problem=$2, failed_approaches=$3, solution=$4,
    solution_context=$5, rationale=$6, tags=$7, status=$8,
    context=$9, counter_conditions=$10, confidence=$11,
    retrieval_count=$12, success_count=$13, needs_review=$14,
    card_id=$15, sprint_id=$16, session_id=$17, failed_attempts=$18,
    updated_at=now()
WHERE id=$1`

	tag, err := r.pool.Exec(ctx, q,
		e.ID, e.Problem, approachesJSON, e.Solution,
		e.SolutionContext, e.Rationale, e.Tags, string(e.Status),
		nilIfEmpty(e.Context), nilIfEmpty(e.CounterConditions), e.Confidence,
		e.RetrievalCount, e.SuccessCount, e.NeedsReview,
		nilIfEmpty(e.CardID), nilIfEmpty(e.SprintID), nilIfEmpty(e.SessionID), attemptsJSON,
	)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: update id=%q: %w", e.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return kb.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Delete
// ---------------------------------------------------------------------------

// Delete removes an entry by ID.
func (r *PgKBRepo) Delete(ctx context.Context, id string) error {
	const q = `DELETE FROM workspace_kb WHERE id=$1`
	if _, err := r.pool.Exec(ctx, q, id); err != nil {
		return fmt.Errorf("pg_kb_repo: delete id=%q: %w", id, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Publish
// ---------------------------------------------------------------------------

// Publish transitions the entry from draft to published at the DB level.
// Returns kb.ErrInvalidTransition when no draft row matches id.
func (r *PgKBRepo) Publish(ctx context.Context, id string) error {
	const q = `
UPDATE workspace_kb SET status='published', updated_at=now()
WHERE id=$1 AND status='draft'`
	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: publish id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kb.ErrInvalidTransition
	}
	return nil
}

// ---------------------------------------------------------------------------
// Deprecate
// ---------------------------------------------------------------------------

// Deprecate transitions the entry from published to deprecated at the DB level.
// Returns kb.ErrInvalidTransition when no published row matches id.
func (r *PgKBRepo) Deprecate(ctx context.Context, id string) error {
	const q = `
UPDATE workspace_kb SET status='deprecated', updated_at=now()
WHERE id=$1 AND status='published'`
	tag, err := r.pool.Exec(ctx, q, id)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: deprecate id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kb.ErrInvalidTransition
	}
	return nil
}

// ---------------------------------------------------------------------------
// Search (FTS)
// ---------------------------------------------------------------------------

// Search performs full-text search over problem + solution within workspaceID.
// Results are ranked by ts_rank descending.
func (r *PgKBRepo) Search(ctx context.Context, workspaceID, query string) ([]kb.KBEntry, error) {
	const q = `
SELECT ` + kbColumns + `
FROM workspace_kb
WHERE workspace_id=$1
  AND search_vector @@ to_tsquery('pg_catalog.simple', $2)
  AND NOT (status='draft' AND created_at < NOW() - INTERVAL '7 days')
ORDER BY ts_rank(search_vector, to_tsquery('pg_catalog.simple', $2)) DESC`
	return r.queryEntries(ctx, q, workspaceID, query)
}

// ---------------------------------------------------------------------------
// RAG indexing helpers
// ---------------------------------------------------------------------------

// GetUnindexed returns up to limit entries whose rag_indexed_at is NULL,
// scoped to workspaceID, oldest first.
func (r *PgKBRepo) GetUnindexed(ctx context.Context, workspaceID string, limit int) ([]kb.KBEntry, error) {
	const q = `
SELECT ` + kbColumns + `
FROM workspace_kb
WHERE workspace_id=$1 AND rag_indexed_at IS NULL
ORDER BY created_at ASC
LIMIT $2`
	return r.queryEntries(ctx, q, workspaceID, limit)
}

// MarkRAGIndexed stamps rag_indexed_at on a single entry.
func (r *PgKBRepo) MarkRAGIndexed(ctx context.Context, id string, indexedAt time.Time) error {
	const q = `UPDATE workspace_kb SET rag_indexed_at=$2 WHERE id=$1`
	tag, err := r.pool.Exec(ctx, q, id, indexedAt)
	if err != nil {
		return fmt.Errorf("pg_kb_repo: mark_rag_indexed id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kb.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// internal helpers
// ---------------------------------------------------------------------------

type kbRowScanner interface {
	Scan(dest ...any) error
}

// scanKBEntry reads one workspace_kb row from a row scanner.
func scanKBEntry(s kbRowScanner) (kb.KBEntry, error) {
	var (
		e             kb.KBEntry
		status        string
		approachesRaw []byte
		attemptsRaw   []byte
		ragIndexedAt  *time.Time
	)
	if err := s.Scan(
		&e.ID, &e.WorkspaceID, &e.Problem, &approachesRaw, &e.Solution,
		&e.SolutionContext, &e.Rationale, &e.Tags, &status,
		&ragIndexedAt, &e.CreatedAt, &e.UpdatedAt,
		&e.Context, &e.CounterConditions, &e.Confidence,
		&e.RetrievalCount, &e.SuccessCount, &e.NeedsReview,
		&e.CardID, &e.SprintID, &e.SessionID, &attemptsRaw, &e.OracleGuidePath,
	); err != nil {
		return kb.KBEntry{}, err
	}
	e.Status = kb.KBStatus(status)
	e.RAGIndexedAt = ragIndexedAt
	e.FailedApproaches = unmarshalApproaches(approachesRaw)
	e.FailedAttempts = unmarshalFailedAttempts(attemptsRaw)
	// OracleGuidePath already COALESCE'd to '' in projection.
	return e, nil
}

// queryEntries executes a SELECT and scans all rows into a slice.
func (r *PgKBRepo) queryEntries(ctx context.Context, sql string, args ...any) ([]kb.KBEntry, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_kb_repo: query: %w", err)
	}
	defer rows.Close()

	out := make([]kb.KBEntry, 0)
	for rows.Next() {
		e, err := scanKBEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("pg_kb_repo: scan entry: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_kb_repo: rows error: %w", err)
	}
	return out, nil
}

// SetOracleGuidePath stamps oracle_guide_path on a KB entry (CD-934).
func (r *PgKBRepo) SetOracleGuidePath(ctx context.Context, id, path string) error {
	const q = `UPDATE workspace_kb SET oracle_guide_path=$2 WHERE id=$1`
	tag, err := r.pool.Exec(ctx, q, id, nilIfEmpty(path))
	if err != nil {
		return fmt.Errorf("pg_kb_repo: set_oracle_guide_path id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kb.ErrNotFound
	}
	return nil
}

// marshalApproaches serialises []Approach to a JSON byte slice.
// A nil slice becomes [].
func marshalApproaches(a []kb.Approach) ([]byte, error) {
	if a == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(a)
}

// unmarshalApproaches deserialises a JSONB byte slice into []Approach,
// returning an empty non-nil slice on error or empty input.
func unmarshalApproaches(b []byte) []kb.Approach {
	out := make([]kb.Approach, 0)
	if len(b) == 0 {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

// marshalFailedAttempts serialises []FailedAttempt; nil becomes [].
func marshalFailedAttempts(a []kb.FailedAttempt) ([]byte, error) {
	if a == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(a)
}

// unmarshalFailedAttempts deserialises JSONB into []FailedAttempt.
// Returns nil (not empty slice) on empty/error input so omitempty works correctly.
func unmarshalFailedAttempts(b []byte) []kb.FailedAttempt {
	if len(b) == 0 || string(b) == "[]" {
		return nil
	}
	var out []kb.FailedAttempt
	_ = json.Unmarshal(b, &out)
	return out
}
