package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

// idxSkillforgeCandidatesTriggerHash is the UNIQUE index name from migration
// 0133, used to disambiguate a trigger_phrase_hash collision (a concurrent
// detection anchored on the same historical KB entry) from any other
// constraint violation on CreateCandidate.
const idxSkillforgeCandidatesTriggerHash = "idx_skillforge_candidates_trigger_hash"

// Compile-time assertion — PgSkillforgeStore must satisfy the full Store port.
var _ skillforge.Store = (*PgSkillforgeStore)(nil)

// PgSkillforgeStore is the pgx/v5 adapter for the skillforge.Store port.
// All SQL is fully parameterised (no user-data concatenation) per OWASP
// SQL-injection prevention guidelines.
type PgSkillforgeStore struct {
	pool *pgxpool.Pool
}

// NewPgSkillforgeStore returns a skillforge store backed by pool. The caller
// owns the pool lifetime.
func NewPgSkillforgeStore(pool *pgxpool.Pool) *PgSkillforgeStore {
	return &PgSkillforgeStore{pool: pool}
}

// skillforgeColumns is the canonical SELECT projection matching
// scanSkillforgeCandidate.
const skillforgeColumns = `id, title, body_template, trigger_phrase, trigger_phrase_hash,
	source_kb_ids, source_card_ids, reuse_count, status, COALESCE(promoted_path, ''),
	created_at, updated_at`

// CreateCandidate inserts a brand-new candidate row (see skillforge.Store for
// why identity is a growing set of KB entry IDs, not a simple upsert key).
// Returns skillforge.ErrCandidateAlreadyExists on a trigger_phrase_hash
// collision — the app layer recovers via GetCandidateByHash + IncrementCandidate.
func (s *PgSkillforgeStore) CreateCandidate(ctx context.Context, c skillforge.SkillCandidate) error {
	sourceKBIDs, sourceCardIDs, err := marshalCandidateSources(c)
	if err != nil {
		return err
	}
	const q = `
INSERT INTO skillforge_candidates
	(id, title, body_template, trigger_phrase, trigger_phrase_hash,
	 source_kb_ids, source_card_ids, reuse_count, status, promoted_path,
	 created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12)`
	_, err = s.pool.Exec(ctx, q,
		c.ID, c.Title, c.BodyTemplate, c.TriggerPhrase, c.TriggerPhraseHash,
		sourceKBIDs, sourceCardIDs, c.ReuseCount, string(c.Status), c.PromotedPath,
		c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == idxSkillforgeCandidatesTriggerHash {
			return skillforge.ErrCandidateAlreadyExists
		}
		return fmt.Errorf("skillforge store: create id=%q: %w", c.ID, err)
	}
	return nil
}

// IncrementCandidate atomically bumps reuse_count and appends newKBID (and
// newCardID, when non-empty and not already present) to
// source_kb_ids/source_card_ids, in a single UPDATE — never read-then-write.
// The WHERE clause makes the whole operation idempotent: if newKBID is
// already recorded, zero rows match and the call is a no-op, not an error.
func (s *PgSkillforgeStore) IncrementCandidate(ctx context.Context, id, newKBID, newCardID string) error {
	const q = `
UPDATE skillforge_candidates
SET reuse_count = reuse_count + 1,
    source_kb_ids = source_kb_ids || to_jsonb($2::text),
    source_card_ids = CASE
        WHEN $3 = '' OR source_card_ids @> to_jsonb($3::text) THEN source_card_ids
        ELSE source_card_ids || to_jsonb($3::text)
    END,
    updated_at = NOW()
WHERE id = $1 AND NOT (source_kb_ids @> to_jsonb($2::text))`
	tag, err := s.pool.Exec(ctx, q, id, newKBID, newCardID)
	if err != nil {
		return fmt.Errorf("skillforge store: increment id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		// Zero rows means either the id doesn't exist, or newKBID is already
		// present (idempotent no-op) — disambiguate with an existence check.
		if _, getErr := s.GetCandidate(ctx, id); errors.Is(getErr, skillforge.ErrCandidateNotFound) {
			return skillforge.ErrCandidateNotFound
		}
		return nil
	}
	return nil
}

// FindCandidateByKBEntryID returns the candidate whose source_kb_ids already
// contains kbEntryID (via the GIN index from migration 0133), or
// skillforge.ErrCandidateNotFound.
func (s *PgSkillforgeStore) FindCandidateByKBEntryID(ctx context.Context, kbEntryID string) (skillforge.SkillCandidate, error) {
	q := `SELECT ` + skillforgeColumns + ` FROM skillforge_candidates WHERE source_kb_ids @> to_jsonb($1::text) LIMIT 1`
	return scanSkillforgeCandidate(s.pool.QueryRow(ctx, q, kbEntryID))
}

// GetCandidateByHash retrieves a candidate by its trigger phrase hash.
func (s *PgSkillforgeStore) GetCandidateByHash(ctx context.Context, hash string) (skillforge.SkillCandidate, error) {
	q := `SELECT ` + skillforgeColumns + ` FROM skillforge_candidates WHERE trigger_phrase_hash = $1`
	return scanSkillforgeCandidate(s.pool.QueryRow(ctx, q, hash))
}

// GetCandidate retrieves a candidate by its ID.
func (s *PgSkillforgeStore) GetCandidate(ctx context.Context, id string) (skillforge.SkillCandidate, error) {
	q := `SELECT ` + skillforgeColumns + ` FROM skillforge_candidates WHERE id = $1`
	return scanSkillforgeCandidate(s.pool.QueryRow(ctx, q, id))
}

// ListCandidates returns candidates filtered by status; an empty status
// applies no filter.
func (s *PgSkillforgeStore) ListCandidates(ctx context.Context, status skillforge.CandidateStatus) ([]skillforge.SkillCandidate, error) {
	q := `SELECT ` + skillforgeColumns + ` FROM skillforge_candidates WHERE ($1 = '' OR status = $1) ORDER BY created_at DESC`
	rows, err := s.pool.Query(ctx, q, string(status))
	if err != nil {
		return nil, fmt.Errorf("skillforge store: list: %w", err)
	}
	defer rows.Close()

	var out []skillforge.SkillCandidate
	for rows.Next() {
		c, err := scanSkillforgeCandidate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCandidate persists the mutable lifecycle fields (Status, PromotedPath)
// of an existing candidate — used after Promote/Reject. It never touches
// ReuseCount/SourceKBIDs/SourceCardIDs, which are owned exclusively by
// CreateCandidate/IncrementCandidate. Returns skillforge.ErrCandidateNotFound
// when id does not exist.
func (s *PgSkillforgeStore) SaveCandidate(ctx context.Context, c skillforge.SkillCandidate) error {
	const q = `
UPDATE skillforge_candidates
SET status = $2, promoted_path = NULLIF($3,''), updated_at = NOW()
WHERE id = $1`
	tag, err := s.pool.Exec(ctx, q, c.ID, string(c.Status), c.PromotedPath)
	if err != nil {
		return fmt.Errorf("skillforge store: save id=%q: %w", c.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return skillforge.ErrCandidateNotFound
	}
	return nil
}

// ── scanning / marshaling helpers ─────────────────────────────────────────────

// scanSkillforgeCandidate reads one SkillCandidate from a pgx row scanner
// (rowScanner is shared package-wide across postgres adapters; see
// pg_entity_repo.go).
func scanSkillforgeCandidate(row rowScanner) (skillforge.SkillCandidate, error) {
	var c skillforge.SkillCandidate
	var status string
	var sourceKBIDs, sourceCardIDs []byte
	err := row.Scan(&c.ID, &c.Title, &c.BodyTemplate, &c.TriggerPhrase, &c.TriggerPhraseHash,
		&sourceKBIDs, &sourceCardIDs, &c.ReuseCount, &status, &c.PromotedPath,
		&c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return skillforge.SkillCandidate{}, skillforge.ErrCandidateNotFound
	}
	if err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge store: scan: %w", err)
	}
	c.Status = skillforge.CandidateStatus(status)
	if err := json.Unmarshal(sourceKBIDs, &c.SourceKBIDs); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge store: unmarshal source_kb_ids: %w", err)
	}
	if err := json.Unmarshal(sourceCardIDs, &c.SourceCardIDs); err != nil {
		return skillforge.SkillCandidate{}, fmt.Errorf("skillforge store: unmarshal source_card_ids: %w", err)
	}
	return c, nil
}

func marshalCandidateSources(c skillforge.SkillCandidate) (sourceKBIDs, sourceCardIDs []byte, err error) {
	if sourceKBIDs, err = json.Marshal(c.SourceKBIDs); err != nil {
		return nil, nil, fmt.Errorf("skillforge store: marshal source_kb_ids: %w", err)
	}
	if sourceCardIDs, err = json.Marshal(c.SourceCardIDs); err != nil {
		return nil, nil, fmt.Errorf("skillforge store: marshal source_card_ids: %w", err)
	}
	return sourceKBIDs, sourceCardIDs, nil
}
