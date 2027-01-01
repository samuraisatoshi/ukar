package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

var (
	_ kanban.DDRRepo       = (*PgDDRRepo)(nil)
	_ kanban.DDRPolicyRepo = (*PgDDRRepo)(nil)
)

// PgDDRRepo implements kanban.DDRRepo and kanban.DDRPolicyRepo using pgx.
type PgDDRRepo struct{ pool *pgxpool.Pool }

// NewPgDDRRepo returns a PgDDRRepo backed by pool.
func NewPgDDRRepo(pool *pgxpool.Pool) *PgDDRRepo {
	return &PgDDRRepo{pool: pool}
}

// Save upserts a DDR scoped by (workspace_id, id).
func (r *PgDDRRepo) Save(ctx context.Context, d kanban.DDR) error {
	const q = `
INSERT INTO ddr (
    id, workspace_id, card_id, title, decision, alternatives_rejected,
    rationale, confidence, status, reversibility, blast_radius,
    required_review_tier, author_id, reviewer_id, review_note,
    content_hash, reviewed_content_hash, superseded_by, evidence_ref,
    forced_override, reviewed_at, activated_at, created_at, updated_at
) VALUES (
    $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24
)
ON CONFLICT (workspace_id, id) DO UPDATE SET
    card_id               = EXCLUDED.card_id,
    title                 = EXCLUDED.title,
    decision              = EXCLUDED.decision,
    alternatives_rejected = EXCLUDED.alternatives_rejected,
    rationale             = EXCLUDED.rationale,
    confidence            = EXCLUDED.confidence,
    status                = EXCLUDED.status,
    reversibility         = EXCLUDED.reversibility,
    blast_radius          = EXCLUDED.blast_radius,
    required_review_tier  = EXCLUDED.required_review_tier,
    author_id             = EXCLUDED.author_id,
    reviewer_id           = EXCLUDED.reviewer_id,
    review_note           = EXCLUDED.review_note,
    content_hash          = EXCLUDED.content_hash,
    reviewed_content_hash = EXCLUDED.reviewed_content_hash,
    superseded_by         = EXCLUDED.superseded_by,
    evidence_ref          = EXCLUDED.evidence_ref,
    forced_override       = EXCLUDED.forced_override,
    reviewed_at           = EXCLUDED.reviewed_at,
    activated_at          = EXCLUDED.activated_at,
    updated_at            = EXCLUDED.updated_at`

	_, err := r.pool.Exec(ctx, q,
		d.ID, d.WorkspaceID, d.CardID, d.Title, d.Decision, d.AlternativesRejected,
		d.Rationale, d.Confidence, string(d.Status), string(d.Reversibility), string(d.BlastRadius),
		string(d.RequiredReviewTier), d.AuthorID, d.ReviewerID, d.ReviewNote,
		d.ContentHash, d.ReviewedContentHash, d.SupersededBy, d.EvidenceRef,
		d.ForcedOverride, d.ReviewedAt, d.ActivatedAt, d.CreatedAt, d.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("ddr: save %q: %w", d.ID, err)
	}
	return nil
}

const ddrSelectCols = `
    id, workspace_id, card_id, title, decision, alternatives_rejected,
    rationale, confidence, status, reversibility, blast_radius,
    required_review_tier, author_id, reviewer_id, review_note,
    content_hash, reviewed_content_hash, superseded_by, evidence_ref,
    forced_override, reviewed_at, activated_at, created_at, updated_at`

// Get returns a DDR by id and workspaceID, or kanban.ErrNotFound if absent.
func (r *PgDDRRepo) Get(ctx context.Context, id, workspaceID string) (kanban.DDR, error) {
	q := `SELECT ` + ddrSelectCols + ` FROM ddr WHERE id = $1 AND workspace_id = $2`
	d, err := scanDDR(r.pool.QueryRow(ctx, q, id, workspaceID))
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
	q := `SELECT ` + ddrSelectCols + ` FROM ddr WHERE workspace_id = $1 ORDER BY created_at DESC`
	rows, err := r.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("ddr: list workspace %q: %w", workspaceID, err)
	}
	defer rows.Close()
	return collectDDRRows(rows)
}

// ListByCard returns all DDRs linked to cardID within workspaceID.
func (r *PgDDRRepo) ListByCard(ctx context.Context, workspaceID, cardID string) ([]kanban.DDR, error) {
	q := `SELECT ` + ddrSelectCols + ` FROM ddr WHERE workspace_id = $1 AND card_id = $2 ORDER BY created_at DESC`
	rows, err := r.pool.Query(ctx, q, workspaceID, cardID)
	if err != nil {
		return nil, fmt.Errorf("ddr: list card %q: %w", cardID, err)
	}
	defer rows.Close()
	return collectDDRRows(rows)
}

// GetPolicy loads the workspace review policy from PostgreSQL.
func (r *PgDDRRepo) GetPolicy(ctx context.Context, workspaceID string) (kanban.ReviewPolicy, bool, error) {
	const q = `SELECT workspace_id, rules_json, policy_hash, updated_by, updated_at FROM kanban_review_policies WHERE workspace_id = $1`
	var p kanban.ReviewPolicy
	var rawRules []byte
	err := r.pool.QueryRow(ctx, q, workspaceID).Scan(&p.WorkspaceID, &rawRules, &p.PolicyHash, &p.UpdatedBy, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return kanban.ReviewPolicy{}, false, nil
	}
	if err != nil {
		return kanban.ReviewPolicy{}, false, fmt.Errorf("ddr policy: get %q: %w", workspaceID, err)
	}
	if len(rawRules) > 0 {
		if uerr := json.Unmarshal(rawRules, &p.Rules); uerr != nil {
			return kanban.ReviewPolicy{}, false, fmt.Errorf("ddr policy: decode rules: %w", uerr)
		}
	}
	return p, true, nil
}

// SavePolicy upserts the workspace review policy in PostgreSQL.
func (r *PgDDRRepo) SavePolicy(ctx context.Context, p kanban.ReviewPolicy) error {
	rules := p.Rules
	if rules == nil {
		rules = []kanban.ReviewPolicyRule{}
	}
	rawRules, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("ddr policy: encode rules: %w", err)
	}
	const q = `
INSERT INTO kanban_review_policies (workspace_id, rules_json, policy_hash, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id) DO UPDATE SET
    rules_json  = EXCLUDED.rules_json,
    policy_hash = EXCLUDED.policy_hash,
    updated_by  = EXCLUDED.updated_by,
    updated_at  = EXCLUDED.updated_at`
	if _, err := r.pool.Exec(ctx, q, p.WorkspaceID, rawRules, p.PolicyHash, p.UpdatedBy, p.UpdatedAt); err != nil {
		return fmt.Errorf("ddr policy: save %q: %w", p.WorkspaceID, err)
	}
	return nil
}

func collectDDRRows(rows pgx.Rows) ([]kanban.DDR, error) {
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

func scanDDR(row pgxScanner) (kanban.DDR, error) {
	var (
		d                         kanban.DDR
		status, rev, blast, tier string
	)
	err := row.Scan(
		&d.ID, &d.WorkspaceID, &d.CardID, &d.Title, &d.Decision, &d.AlternativesRejected,
		&d.Rationale, &d.Confidence, &status, &rev, &blast,
		&tier, &d.AuthorID, &d.ReviewerID, &d.ReviewNote,
		&d.ContentHash, &d.ReviewedContentHash, &d.SupersededBy, &d.EvidenceRef,
		&d.ForcedOverride, &d.ReviewedAt, &d.ActivatedAt, &d.CreatedAt, &d.UpdatedAt,
	)
	d.Status = kanban.DDRStatus(status)
	d.Reversibility = kanban.DDRReversibility(rev)
	d.BlastRadius = kanban.DDRBlastRadius(blast)
	d.RequiredReviewTier = kanban.DDRReviewTier(tier)
	return d, err
}
