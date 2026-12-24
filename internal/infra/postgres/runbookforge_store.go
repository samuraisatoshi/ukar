package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

// idxRunbookCandidatesWsSig is the UNIQUE index from migration 0147 used to
// disambiguate an op-signature collision (a concurrent second-sighting both
// creating a candidate) from any other constraint violation on CreateCandidate.
const idxRunbookCandidatesWsSig = "idx_runbook_candidates_ws_sig"

// Compile-time assertions — the adapters must satisfy the full domain ports.
var _ runbookforge.Store = (*PgRunbookforgeStore)(nil)
var _ runbookforge.ObservationStore = (*PgRunbookforgeObservationStore)(nil)

// PgRunbookforgeStore is the pgx/v5 adapter for runbookforge.Store. All SQL is
// fully parameterised (no user-data concatenation) and workspace-scoped.
type PgRunbookforgeStore struct {
	pool *pgxpool.Pool
}

// NewPgRunbookforgeStore returns a candidate store backed by pool.
func NewPgRunbookforgeStore(pool *pgxpool.Pool) *PgRunbookforgeStore {
	return &PgRunbookforgeStore{pool: pool}
}

const runbookCandidateColumns = `id, workspace_id, title, op_skeleton, op_signature_hash,
	sample_masked, source_occurrence_ids, reuse_count, status, COALESCE(promoted_runbook_id, ''),
	created_at, updated_at`

// CreateCandidate inserts a brand-new candidate. Returns
// runbookforge.ErrCandidateAlreadyExists on an (workspace_id, op_signature_hash)
// collision — the app layer recovers via GetCandidateByHash + IncrementCandidate.
func (s *PgRunbookforgeStore) CreateCandidate(ctx context.Context, c runbookforge.RunbookCandidate) error {
	occ, err := json.Marshal(c.SourceOccurrenceIDs)
	if err != nil {
		return fmt.Errorf("runbookforge store: marshal source_occurrence_ids: %w", err)
	}
	const q = `
INSERT INTO runbook_candidates
	(id, workspace_id, title, op_skeleton, op_signature_hash,
	 sample_masked, source_occurrence_ids, reuse_count, status, promoted_runbook_id,
	 created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12)`
	_, err = s.pool.Exec(ctx, q,
		c.ID, c.WorkspaceID, c.Title, c.OpSkeleton, c.OpSignatureHash,
		c.SampleMasked, occ, c.ReuseCount, string(c.Status), c.PromotedRunbookID,
		c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == idxRunbookCandidatesWsSig {
			return runbookforge.ErrCandidateAlreadyExists
		}
		return fmt.Errorf("runbookforge store: create id=%q: %w", c.ID, err)
	}
	return nil
}

// IncrementCandidate atomically bumps reuse_count, appends occurrenceID to
// source_occurrence_ids (idempotent via the NOT-contains WHERE guard) and
// refreshes sample_masked, in a single UPDATE. id is the globally-unique PK.
func (s *PgRunbookforgeStore) IncrementCandidate(ctx context.Context, id, occurrenceID, sampleMasked string) error {
	const q = `
UPDATE runbook_candidates
SET reuse_count = reuse_count + 1,
    source_occurrence_ids = source_occurrence_ids || to_jsonb($2::text),
    sample_masked = $3,
    updated_at = NOW()
WHERE id = $1 AND NOT (source_occurrence_ids @> to_jsonb($2::text))`
	tag, err := s.pool.Exec(ctx, q, id, occurrenceID, sampleMasked)
	if err != nil {
		return fmt.Errorf("runbookforge store: increment id=%q: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		// Zero rows: either id doesn't exist, or occurrenceID is already recorded
		// (idempotent no-op). Disambiguate with an existence check.
		var exists bool
		if e := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM runbook_candidates WHERE id=$1)`, id).Scan(&exists); e != nil {
			return fmt.Errorf("runbookforge store: increment existence id=%q: %w", id, e)
		}
		if !exists {
			return runbookforge.ErrCandidateNotFound
		}
	}
	return nil
}

// GetCandidateByHash retrieves a candidate by (workspaceID, opSignatureHash).
func (s *PgRunbookforgeStore) GetCandidateByHash(ctx context.Context, workspaceID, opSignatureHash string) (runbookforge.RunbookCandidate, error) {
	q := `SELECT ` + runbookCandidateColumns + ` FROM runbook_candidates WHERE workspace_id=$1 AND op_signature_hash=$2`
	return scanRunbookCandidate(s.pool.QueryRow(ctx, q, workspaceID, opSignatureHash))
}

// GetCandidate retrieves a candidate by (workspaceID, id).
func (s *PgRunbookforgeStore) GetCandidate(ctx context.Context, workspaceID, id string) (runbookforge.RunbookCandidate, error) {
	q := `SELECT ` + runbookCandidateColumns + ` FROM runbook_candidates WHERE workspace_id=$1 AND id=$2`
	return scanRunbookCandidate(s.pool.QueryRow(ctx, q, workspaceID, id))
}

// ListCandidates returns a workspace's candidates filtered by status ("" = all).
func (s *PgRunbookforgeStore) ListCandidates(ctx context.Context, workspaceID string, status runbookforge.CandidateStatus) ([]runbookforge.RunbookCandidate, error) {
	q := `SELECT ` + runbookCandidateColumns + ` FROM runbook_candidates WHERE workspace_id=$1 AND ($2='' OR status=$2) ORDER BY created_at DESC`
	rows, err := s.pool.Query(ctx, q, workspaceID, string(status))
	if err != nil {
		return nil, fmt.Errorf("runbookforge store: list: %w", err)
	}
	defer rows.Close()
	var out []runbookforge.RunbookCandidate
	for rows.Next() {
		c, err := scanRunbookCandidate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveCandidate persists the mutable lifecycle fields (Status,
// PromotedRunbookID) — never ReuseCount/SourceOccurrenceIDs.
func (s *PgRunbookforgeStore) SaveCandidate(ctx context.Context, c runbookforge.RunbookCandidate) error {
	const q = `
UPDATE runbook_candidates
SET status=$3, promoted_runbook_id=NULLIF($4,''), updated_at=NOW()
WHERE workspace_id=$1 AND id=$2`
	tag, err := s.pool.Exec(ctx, q, c.WorkspaceID, c.ID, string(c.Status), c.PromotedRunbookID)
	if err != nil {
		return fmt.Errorf("runbookforge store: save id=%q: %w", c.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return runbookforge.ErrCandidateNotFound
	}
	return nil
}

func scanRunbookCandidate(row rowScanner) (runbookforge.RunbookCandidate, error) {
	var c runbookforge.RunbookCandidate
	var status string
	var occ []byte
	err := row.Scan(&c.ID, &c.WorkspaceID, &c.Title, &c.OpSkeleton, &c.OpSignatureHash,
		&c.SampleMasked, &occ, &c.ReuseCount, &status, &c.PromotedRunbookID,
		&c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return runbookforge.RunbookCandidate{}, runbookforge.ErrCandidateNotFound
	}
	if err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge store: scan: %w", err)
	}
	c.Status = runbookforge.CandidateStatus(status)
	if err := json.Unmarshal(occ, &c.SourceOccurrenceIDs); err != nil {
		return runbookforge.RunbookCandidate{}, fmt.Errorf("runbookforge store: unmarshal source_occurrence_ids: %w", err)
	}
	return c, nil
}

// ── Observation store ──────────────────────────────────────────────────────────

// PgRunbookforgeObservationStore is the pgx/v5 adapter for
// runbookforge.ObservationStore.
type PgRunbookforgeObservationStore struct {
	pool *pgxpool.Pool
}

// NewPgRunbookforgeObservationStore returns an observation store backed by pool.
func NewPgRunbookforgeObservationStore(pool *pgxpool.Pool) *PgRunbookforgeObservationStore {
	return &PgRunbookforgeObservationStore{pool: pool}
}

const runbookObservationColumns = `id, workspace_id, op_signature_hash, op_skeleton, sample_masked,
	first_occurrence_id, COALESCE(candidate_id, ''), created_at`

// UpsertSighting inserts obs iff (workspace_id, op_signature_hash) is new
// (isNew=true), otherwise returns the existing row (isNew=false). The
// ON CONFLICT DO NOTHING makes the first-sighting race atomic.
func (s *PgRunbookforgeObservationStore) UpsertSighting(ctx context.Context, obs runbookforge.Observation) (bool, runbookforge.Observation, error) {
	const ins = `
INSERT INTO runbook_observations
	(id, workspace_id, op_signature_hash, op_skeleton, sample_masked, first_occurrence_id, candidate_id, created_at, embedding)
VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9::vector)
ON CONFLICT (workspace_id, op_signature_hash) DO NOTHING`
	var emb any // nil => NULL::vector (exact-hash-only mode); else a pgvector literal
	if len(obs.Embedding) > 0 {
		emb = encodePgVector(obs.Embedding)
	}
	tag, err := s.pool.Exec(ctx, ins,
		obs.ID, obs.WorkspaceID, obs.OpSignatureHash, obs.OpSkeleton, obs.SampleMasked,
		obs.FirstOccurrenceID, obs.CandidateID, obs.CreatedAt, emb)
	if err != nil {
		return false, runbookforge.Observation{}, fmt.Errorf("runbookforge store: upsert sighting: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, obs, nil
	}
	existing, err := s.getByHash(ctx, obs.WorkspaceID, obs.OpSignatureHash)
	if err != nil {
		return false, runbookforge.Observation{}, err
	}
	return false, existing, nil
}

// LinkCandidate sets candidate_id on the observation identified by
// (workspaceID, opSignatureHash).
func (s *PgRunbookforgeObservationStore) LinkCandidate(ctx context.Context, workspaceID, opSignatureHash, candidateID string) error {
	const q = `UPDATE runbook_observations SET candidate_id=NULLIF($3,'') WHERE workspace_id=$1 AND op_signature_hash=$2`
	tag, err := s.pool.Exec(ctx, q, workspaceID, opSignatureHash, candidateID)
	if err != nil {
		return fmt.Errorf("runbookforge store: link candidate: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return runbookforge.ErrObservationNotFound
	}
	return nil
}

// SearchSimilar returns prior observations whose embedding is nearest to
// queryEmbedding (pgvector cosine distance), bounded by k and scoped to the
// workspace, nearest first. Only rows with a stored embedding are considered
// (exact-hash-only observations store NULL). An empty query or k<=0 returns
// (nil, nil) so the detector falls back to exact-hash matching.
func (s *PgRunbookforgeObservationStore) SearchSimilar(ctx context.Context, workspaceID string, queryEmbedding []float32, k int) ([]runbookforge.Observation, error) {
	if len(queryEmbedding) == 0 || k <= 0 {
		return nil, nil
	}
	q := `SELECT ` + runbookObservationColumns + `
FROM runbook_observations
WHERE workspace_id=$1 AND embedding IS NOT NULL
ORDER BY embedding <=> $2::vector
LIMIT $3`
	rows, err := s.pool.Query(ctx, q, workspaceID, encodePgVector(queryEmbedding), k)
	if err != nil {
		return nil, fmt.Errorf("runbookforge store: search similar: %w", err)
	}
	defer rows.Close()
	var out []runbookforge.Observation
	for rows.Next() {
		o, err := scanRunbookObservation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *PgRunbookforgeObservationStore) getByHash(ctx context.Context, workspaceID, opSignatureHash string) (runbookforge.Observation, error) {
	q := `SELECT ` + runbookObservationColumns + ` FROM runbook_observations WHERE workspace_id=$1 AND op_signature_hash=$2`
	return scanRunbookObservation(s.pool.QueryRow(ctx, q, workspaceID, opSignatureHash))
}

func scanRunbookObservation(row rowScanner) (runbookforge.Observation, error) {
	var o runbookforge.Observation
	err := row.Scan(&o.ID, &o.WorkspaceID, &o.OpSignatureHash, &o.OpSkeleton, &o.SampleMasked,
		&o.FirstOccurrenceID, &o.CandidateID, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return runbookforge.Observation{}, runbookforge.ErrObservationNotFound
	}
	if err != nil {
		return runbookforge.Observation{}, fmt.Errorf("runbookforge store: observation scan: %w", err)
	}
	return o, nil
}
