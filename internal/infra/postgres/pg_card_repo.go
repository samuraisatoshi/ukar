package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// Compile-time assertions — PgCardRepo must satisfy every card port.
var (
	_ kanban.CardReader         = (*PgCardRepo)(nil)
	_ kanban.CardQuerier        = (*PgCardRepo)(nil)
	_ kanban.CardWriter         = (*PgCardRepo)(nil)
	_ kanban.CardCriteriaWriter = (*PgCardRepo)(nil)
	_ kanban.CardLinkWriter     = (*PgCardRepo)(nil)
	_ kanban.CardMetadataWriter = (*PgCardRepo)(nil)
)

// PgCardRepo is the pgx/v5 adapter for the kanban card ports. It is scoped to a
// single workspace supplied at construction; every query filters by, and every
// insert stamps, that workspace. Card.WorkspaceID must be non-empty for all
// write operations — SaveCard enforces this invariant before any INSERT.
//
// All SQL is fully parameterised (no user-data concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgCardRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
	authorizer  workspace.Authorizer
}

// NewPgCardRepo returns a card repo bound to workspaceID and backed by pool.
// The caller owns the pool lifetime.
func NewPgCardRepo(pool *pgxpool.Pool, workspaceID string) *PgCardRepo {
	return &PgCardRepo{pool: pool, workspaceID: workspaceID}
}

// WithAuthorizer attaches a workspace authorizer that validates cross-workspace
// ListCards overrides. Call before using the repo; returns the same instance.
func (r *PgCardRepo) WithAuthorizer(auth workspace.Authorizer) *PgCardRepo {
	r.authorizer = auth
	return r
}

const cardColumns = `id, title, description, status, priority, epic_id, sprint_id,
	agent, scope_doc, git_phase, branch, created_at, started_at, done_at, metadata,
	COALESCE(target_workspace_id,'') AS target_workspace_id,
	COALESCE(workspace_id,'') AS workspace_id, origin`

// ---------------------------------------------------------------------------
// CardWriter
// ---------------------------------------------------------------------------

// SaveCard upserts the card row by ID and replaces its acceptance criteria with
// c.Criteria, all in a single transaction (idempotent). Dependency and block
// links are managed separately via the CardLinkWriter methods.
func (r *PgCardRepo) SaveCard(ctx context.Context, c kanban.Card) error {
	if c.WorkspaceID == "" {
		return fmt.Errorf("workspace_id obrigatorio")
	}
	if c.ID == "" {
		id, err := r.nextID(ctx)
		if err != nil {
			return fmt.Errorf("pg_card_repo: generate id: %w", err)
		}
		c.ID = id
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pg_card_repo: begin save id=%q: %w", c.ID, err)
	}

	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op

	meta, err := marshalMeta(c.Metadata)
	if err != nil {
		return fmt.Errorf("pg_card_repo: marshal metadata id=%q: %w", c.ID, err)
	}

	const q = `
INSERT INTO kb_cards
    (id, workspace_id, title, description, status, priority, epic_id, sprint_id,
     agent, scope_doc, git_phase, branch, created_at, started_at, metadata, target_workspace_id, done_at, origin)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
ON CONFLICT (id, workspace_id) DO UPDATE SET
    title=EXCLUDED.title, description=EXCLUDED.description, status=EXCLUDED.status,
    priority=EXCLUDED.priority, epic_id=EXCLUDED.epic_id, sprint_id=EXCLUDED.sprint_id,
    agent=EXCLUDED.agent, scope_doc=EXCLUDED.scope_doc, git_phase=EXCLUDED.git_phase,
    branch=EXCLUDED.branch, started_at=EXCLUDED.started_at, metadata=EXCLUDED.metadata,
    target_workspace_id=EXCLUDED.target_workspace_id, done_at=EXCLUDED.done_at,
    origin=EXCLUDED.origin`

	origin := string(c.Origin)
	if origin == "" {
		origin = string(kanban.OriginPlanned)
	}
	if _, err := tx.Exec(ctx, q,
		c.ID, r.workspaceID, c.Title, c.Description, string(c.Status), string(c.Priority),
		nullString(c.EpicID), nullString(c.SprintID), c.Agent, c.ScopeDoc,
		string(c.GitPhase), c.Branch, c.CreatedAt, nullTime(c.StartedAt), meta,
		nullString(c.TargetWorkspaceID), nullTime(c.DoneAt), origin,
	); err != nil {
		return fmt.Errorf("pg_card_repo: save id=%q: %w", c.ID, err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM kb_criteria WHERE card_id=$1 AND workspace_id=$2`, c.ID, r.workspaceID); err != nil {
		return fmt.Errorf("pg_card_repo: clear criteria id=%q: %w", c.ID, err)
	}
	for i, cr := range c.Criteria {
		if _, err := tx.Exec(ctx,
			`INSERT INTO kb_criteria (card_id, workspace_id, position, description, met, rule_id) VALUES ($1,$2,$3,$4,$5,$6)`,
			c.ID, r.workspaceID, i, cr.Description, cr.Met, cr.RuleID,
		); err != nil {
			return fmt.Errorf("pg_card_repo: insert criterion id=%q pos=%d: %w", c.ID, i, err)
		}
	}
	return tx.Commit(ctx)
}

// MoveCard persists a status transition. The FSM/WIP/precondition checks are
// the application layer's responsibility; this method only writes the column.
func (r *PgCardRepo) MoveCard(ctx context.Context, id string, to kanban.CardStatus) error {
	const q = `UPDATE kb_cards SET status=$3 WHERE workspace_id=$1 AND id=$2`
	tag, err := r.pool.Exec(ctx, q, r.workspaceID, id, string(to))
	if err != nil {
		return fmt.Errorf("pg_card_repo: move id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kanban.ErrNotFound
	}
	return nil
}

// DeleteCard removes the card; dependent criteria/gates/links cascade.
func (r *PgCardRepo) DeleteCard(ctx context.Context, id string) error {
	const q = `DELETE FROM kb_cards WHERE workspace_id=$1 AND id=$2`
	if _, err := r.pool.Exec(ctx, q, r.workspaceID, id); err != nil {
		return fmt.Errorf("pg_card_repo: delete id=%q: %w", id, err)
	}
	return nil
}

// SetGitState records the git phase and branch for the card.
func (r *PgCardRepo) SetGitState(ctx context.Context, id string, phase kanban.GitPhase, branch string) error {
	const q = `UPDATE kb_cards SET git_phase=$3, branch=$4 WHERE workspace_id=$1 AND id=$2`
	tag, err := r.pool.Exec(ctx, q, r.workspaceID, id, string(phase), branch)
	if err != nil {
		return fmt.Errorf("pg_card_repo: set_git_state id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return kanban.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// CardReader
// ---------------------------------------------------------------------------

// GetCard returns the fully-assembled card (row + criteria + links) or
// kanban.ErrNotFound.
func (r *PgCardRepo) GetCard(ctx context.Context, id string) (kanban.Card, error) {
	q := `SELECT ` + cardColumns + ` FROM kb_cards WHERE workspace_id=$1 AND id=$2`
	c, err := scanCard(r.pool.QueryRow(ctx, q, r.workspaceID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return kanban.Card{}, kanban.ErrNotFound
	}
	if err != nil {
		return kanban.Card{}, fmt.Errorf("pg_card_repo: get id=%q: %w", id, err)
	}
	if err := r.hydrate(ctx, &c); err != nil {
		return kanban.Card{}, err
	}
	return c, nil
}

// ListCards returns cards matching the filter. Terminal cards (done/discarded)
// are excluded unless f.IncludeDone is set. When f.WorkspaceID differs from
// the repo's bound workspace, the authorizer (if set) validates the request;
// absent authorizer allows all overrides for backwards-compatibility.
func (r *PgCardRepo) ListCards(ctx context.Context, f kanban.CardFilter) ([]kanban.Card, error) {
	q := `SELECT ` + cardColumns + ` FROM kb_cards WHERE workspace_id=$1`
	wsID := r.workspaceID
	if f.WorkspaceID != "" && f.WorkspaceID != r.workspaceID {
		if r.authorizer != nil {
			ok, err := r.authorizer.IsAuthorized(ctx, r.workspaceID, f.WorkspaceID)
			if err != nil {
				return nil, fmt.Errorf("pg_card_repo: auth check: %w", err)
			}
			if !ok {
				return nil, workspace.ErrUnauthorized
			}
		}
		wsID = f.WorkspaceID
	} else if f.WorkspaceID != "" {
		wsID = f.WorkspaceID
	}
	args := []any{wsID}
	if f.Status != "" {
		args = append(args, string(f.Status))
		q += fmt.Sprintf(" AND status=$%d", len(args))
	}
	if f.SprintID != "" {
		args = append(args, f.SprintID)
		q += fmt.Sprintf(" AND sprint_id=$%d", len(args))
	}
	if f.EpicID != "" {
		args = append(args, f.EpicID)
		q += fmt.Sprintf(" AND epic_id=$%d", len(args))
	}
	if !f.IncludeDone {
		q += " AND status NOT IN ('done','discarded')"
	}
	q += " ORDER BY created_at"
	if f.Limit > 0 {
		args = append(args, f.Limit)
		q += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	return r.queryCards(ctx, q, args...)
}

// ---------------------------------------------------------------------------
// internal helpers
// ---------------------------------------------------------------------------

// hydrate loads the card's criteria and dependency/block links.
func (r *PgCardRepo) hydrate(ctx context.Context, c *kanban.Card) error {
	crit, err := r.loadCriteria(ctx, c.ID)
	if err != nil {
		return err
	}
	c.Criteria = crit
	deps, blocks, err := r.loadLinks(ctx, c.ID)
	if err != nil {
		return err
	}
	c.DependsOn, c.Blocks = deps, blocks
	return nil
}

func (r *PgCardRepo) loadCriteria(ctx context.Context, id string) ([]kanban.Criterion, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT description, met, COALESCE(rule_id,'') FROM kb_criteria WHERE card_id=$1 AND workspace_id=$2 ORDER BY position`, id, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("pg_card_repo: load criteria id=%q: %w", id, err)
	}
	defer rows.Close()
	out := make([]kanban.Criterion, 0)
	for rows.Next() {
		var cr kanban.Criterion
		if err := rows.Scan(&cr.Description, &cr.Met, &cr.RuleID); err != nil {
			return nil, fmt.Errorf("pg_card_repo: scan criterion id=%q: %w", id, err)
		}
		out = append(out, cr)
	}
	return out, rows.Err()
}

func (r *PgCardRepo) loadLinks(ctx context.Context, id string) (deps, blocks []string, err error) {
	rows, err := r.pool.Query(ctx,
		`SELECT target_id, relation FROM kb_dependencies WHERE card_id=$1 AND workspace_id=$2 ORDER BY target_id`, id, r.workspaceID)
	if err != nil {
		return nil, nil, fmt.Errorf("pg_card_repo: load links id=%q: %w", id, err)
	}
	defer rows.Close()
	deps, blocks = []string{}, []string{}
	for rows.Next() {
		var target, rel string
		if err := rows.Scan(&target, &rel); err != nil {
			return nil, nil, fmt.Errorf("pg_card_repo: scan link id=%q: %w", id, err)
		}
		if rel == "blocks" {
			blocks = append(blocks, target)
		} else {
			deps = append(deps, target)
		}
	}
	return deps, blocks, rows.Err()
}

func (r *PgCardRepo) queryCards(ctx context.Context, sql string, args ...any) ([]kanban.Card, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("pg_card_repo: query: %w", err)
	}
	cards := make([]kanban.Card, 0)
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("pg_card_repo: scan card: %w", err)
		}
		cards = append(cards, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range cards {
		if err := r.hydrate(ctx, &cards[i]); err != nil {
			return nil, err
		}
	}
	return cards, nil
}

// scanCard reads one card row (without criteria/links) from a row scanner.
func scanCard(s rowScanner) (kanban.Card, error) {
	var (
		c                kanban.Card
		status, priority string
		gitPhase         string
		origin           string
		epicID, sprintID *string
		startedAt        *time.Time
		doneAt           *time.Time
		metaRaw          []byte
	)
	if err := s.Scan(&c.ID, &c.Title, &c.Description, &status, &priority,
		&epicID, &sprintID, &c.Agent, &c.ScopeDoc, &gitPhase, &c.Branch,
		&c.CreatedAt, &startedAt, &doneAt, &metaRaw, &c.TargetWorkspaceID, &c.WorkspaceID, &origin); err != nil {

		return kanban.Card{}, err
	}
	c.Status = kanban.CardStatus(status)
	c.Priority = kanban.Priority(priority)
	c.GitPhase = kanban.GitPhase(gitPhase)
	c.Origin = kanban.CardOrigin(origin)
	if epicID != nil {
		c.EpicID = *epicID
	}
	if sprintID != nil {
		c.SprintID = *sprintID
	}
	if startedAt != nil {
		c.StartedAt = *startedAt
	}
	if doneAt != nil {
		c.DoneAt = *doneAt
	}
	c.Metadata = unmarshalMeta(metaRaw)
	return c, nil
}

// marshalMeta serialises a string map to a JSON byte slice. A nil map becomes {}.
func marshalMeta(m map[string]string) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(m)
}

// unmarshalMeta deserialises a JSONB byte slice into a string map, returning an
// empty non-nil map on error or empty input.
func unmarshalMeta(b []byte) map[string]string {
	m := make(map[string]string)
	if len(b) == 0 {
		return m
	}
	_ = json.Unmarshal(b, &m)
	return m
}

// ── CardMetadataWriter ────────────────────────────────────────────────────────

// SetMetadata writes a single key into the card's metadata JSONB using jsonb_set.
// Returns kanban.ErrNotFound when no card matches workspace+id.
func (r *PgCardRepo) SetMetadata(ctx context.Context, cardID, key, value string) error {
	const q = `
UPDATE kb_cards
SET metadata = jsonb_set(metadata, ARRAY[$1::text], to_jsonb($2::text))
WHERE workspace_id=$3 AND id=$4`
	tag, err := r.pool.Exec(ctx, q, key, value, r.workspaceID, cardID)
	if err != nil {
		return fmt.Errorf("pg_card_repo: set_metadata id=%q key=%q: %w", cardID, key, err)
	}
	if tag.RowsAffected() == 0 {
		return kanban.ErrNotFound
	}
	return nil
}

// GetMetadata reads a single key from the card's metadata JSONB.
// Returns ("", kanban.ErrNotFound) when the card is absent or the key is missing.
func (r *PgCardRepo) GetMetadata(ctx context.Context, cardID, key string) (string, error) {
	const q = `SELECT metadata->>$1 FROM kb_cards WHERE workspace_id=$2 AND id=$3`
	var val *string
	if err := r.pool.QueryRow(ctx, q, key, r.workspaceID, cardID).Scan(&val); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", kanban.ErrNotFound
		}
		return "", fmt.Errorf("pg_card_repo: get_metadata id=%q key=%q: %w", cardID, key, err)
	}
	if val == nil {
		return "", kanban.ErrNotFound
	}
	return *val, nil
}

// nullString maps an empty string to a SQL NULL pointer.
func nullString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nullTime maps a zero time to a SQL NULL pointer.
func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// nextID atomically increments the workspace sequence and returns the next card ID.
// Returns a wrapped error when no sequence row exists for this workspace — callers
// must seed workspace_sequences via workspace.register before creating cards.
func (r *PgCardRepo) nextID(ctx context.Context) (string, error) {
	var prefix string
	var nextVal int64
	err := r.pool.QueryRow(ctx,
		`UPDATE workspace_sequences
		 SET next_val = next_val + 1
		 WHERE workspace_id = $1
		 RETURNING prefix, next_val`,
		r.workspaceID,
	).Scan(&prefix, &nextVal)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// CD-743: fail-clear instead of an opaque "no rows" — the workspace
			// has no sequence; it must be seeded (workspace.register / backfill 0063).
			return "", fmt.Errorf("nextID workspace=%q: no workspace_sequences row — register the workspace before creating cards with auto-id", r.workspaceID)
		}
		return "", fmt.Errorf("nextID workspace=%q: %w", r.workspaceID, err)
	}
	return fmt.Sprintf("%s-%d", prefix, nextVal), nil
}

// GenerateCardID satisfies kanban.CardWriter by delegating to nextID.
// Exposed so CardService.Create can obtain a server-assigned ID when the
// caller does not supply one (CD-632).
func (r *PgCardRepo) GenerateCardID(ctx context.Context) (string, error) {
	return r.nextID(ctx)
}
