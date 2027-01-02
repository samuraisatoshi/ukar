package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

var (
	_ swarm.ClaimRepository        = (*PgOrgLanderRepo)(nil)
	_ swarm.LandingQueueRepository = (*PgOrgLanderRepo)(nil)
)

// PgOrgLanderRepo persists claim-first ownership and the single-writer Lander queue.
type PgOrgLanderRepo struct {
	pool *pgxpool.Pool
}

// NewPgOrgLanderRepo constructs a PgOrgLanderRepo backed by pool.
func NewPgOrgLanderRepo(pool *pgxpool.Pool) *PgOrgLanderRepo {
	return &PgOrgLanderRepo{pool: pool}
}

// Claim atomically inserts or renews a claim when unowned, owned by the same actor, or expired.
func (r *PgOrgLanderRepo) Claim(ctx context.Context, claim swarm.CardClaim, now time.Time) (swarm.CardClaim, error) {
	const q = `
INSERT INTO kb_card_claims (workspace_id, card_id, claimed_by, org_role, claimed_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, card_id) DO UPDATE SET
    claimed_by = EXCLUDED.claimed_by,
    org_role   = EXCLUDED.org_role,
    claimed_at = EXCLUDED.claimed_at,
    expires_at = EXCLUDED.expires_at
WHERE kb_card_claims.claimed_by = EXCLUDED.claimed_by
   OR kb_card_claims.expires_at <= $7
RETURNING workspace_id, card_id, claimed_by, org_role, claimed_at, expires_at`
	var out swarm.CardClaim
	var role string
	err := r.pool.QueryRow(ctx, q,
		claim.WorkspaceID, claim.CardID, claim.ClaimedBy, string(claim.OrgRole),
		claim.ClaimedAt, claim.ExpiresAt, now,
	).Scan(&out.WorkspaceID, &out.CardID, &out.ClaimedBy, &role, &out.ClaimedAt, &out.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return swarm.CardClaim{}, swarm.ErrCardAlreadyClaimed
	}
	if err != nil {
		return swarm.CardClaim{}, fmt.Errorf("pg_org_lander: claim: %w", err)
	}
	out.OrgRole = swarm.OrgRole(role)
	return out, nil
}

// Release removes a claim when owned by actor or force is true.
func (r *PgOrgLanderRepo) Release(ctx context.Context, wsID, cardID, actor string, force bool) error {
	if force {
		_, err := r.pool.Exec(ctx, `DELETE FROM kb_card_claims WHERE workspace_id = $1 AND card_id = $2`, wsID, cardID)
		return err
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM kb_card_claims WHERE workspace_id = $1 AND card_id = $2 AND claimed_by = $3`, wsID, cardID, actor)
	if err != nil {
		return fmt.Errorf("pg_org_lander: release: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kb_card_claims WHERE workspace_id = $1 AND card_id = $2)`, wsID, cardID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return swarm.ErrClaimNotOwned
	}
	return nil
}

// Get fetches one claim row for (wsID, cardID).
func (r *PgOrgLanderRepo) Get(ctx context.Context, wsID, cardID string) (swarm.CardClaim, bool, error) {
	const q = `SELECT workspace_id, card_id, claimed_by, org_role, claimed_at, expires_at FROM kb_card_claims WHERE workspace_id = $1 AND card_id = $2`
	var out swarm.CardClaim
	var role string
	err := r.pool.QueryRow(ctx, q, wsID, cardID).Scan(&out.WorkspaceID, &out.CardID, &out.ClaimedBy, &role, &out.ClaimedAt, &out.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return swarm.CardClaim{}, false, nil
	}
	if err != nil {
		return swarm.CardClaim{}, false, fmt.Errorf("pg_org_lander: get claim: %w", err)
	}
	out.OrgRole = swarm.OrgRole(role)
	return out, true, nil
}

// ListActive returns all unexpired card claims for wsID ordered by claimed_at ascending.
func (r *PgOrgLanderRepo) ListActive(ctx context.Context, wsID string, now time.Time) ([]swarm.CardClaim, error) {
	const q = `
SELECT workspace_id, card_id, claimed_by, org_role, claimed_at, expires_at
FROM kb_card_claims
WHERE workspace_id = $1 AND expires_at > $2
ORDER BY claimed_at ASC, card_id ASC`
	rows, err := r.pool.Query(ctx, q, wsID, now)
	if err != nil {
		return nil, fmt.Errorf("pg_org_lander: list active claims: %w", err)
	}
	defer rows.Close()
	out := make([]swarm.CardClaim, 0)
	for rows.Next() {
		var c swarm.CardClaim
		var role string
		if err := rows.Scan(&c.WorkspaceID, &c.CardID, &c.ClaimedBy, &role, &c.ClaimedAt, &c.ExpiresAt); err != nil {
			return nil, fmt.Errorf("pg_org_lander: scan active claim: %w", err)
		}
		c.OrgRole = swarm.OrgRole(role)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pg_org_lander: active claims rows: %w", err)
	}
	return out, nil
}

// Enqueue inserts a new queued landing request.
func (r *PgOrgLanderRepo) Enqueue(ctx context.Context, req swarm.LandingRequest) (swarm.LandingRequest, error) {
	gatesJSON, err := json.Marshal(req.GateSummary)
	if err != nil {
		return swarm.LandingRequest{}, fmt.Errorf("pg_org_lander: marshal gates: %w", err)
	}
	const q = `
INSERT INTO swarm_landing_queue
    (workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, status, gate_summary, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, lander_id, status, gate_summary, error_reason, created_at, started_at, finished_at`
	return scanLanding(r.pool.QueryRow(ctx, q,
		req.WorkspaceID, req.ID, req.CardID, req.SourceBranch, req.TargetBranch,
		req.RequestedBy, string(req.ClaimedRole), string(req.Status), gatesJSON, req.CreatedAt,
	))
}

// AcquireNext atomically locks the oldest queued landing into verifying under uq_swarm_landing_verifying.
func (r *PgOrgLanderRepo) AcquireNext(ctx context.Context, wsID, targetBranch, landerID string, now time.Time) (swarm.LandingRequest, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return swarm.LandingRequest{}, fmt.Errorf("pg_org_lander: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM swarm_landing_queue WHERE workspace_id = $1 AND target_branch = $2 AND status = 'verifying')`, wsID, targetBranch).Scan(&busy); err != nil {
		return swarm.LandingRequest{}, err
	}
	if busy {
		return swarm.LandingRequest{}, swarm.ErrLandingSlotBusy
	}

	var nextID string
	err = tx.QueryRow(ctx, `
SELECT id FROM swarm_landing_queue
WHERE workspace_id = $1 AND target_branch = $2 AND status = 'queued'
ORDER BY created_at ASC, id ASC
LIMIT 1
FOR UPDATE SKIP LOCKED`, wsID, targetBranch).Scan(&nextID)
	if errors.Is(err, pgx.ErrNoRows) {
		return swarm.LandingRequest{}, swarm.ErrLandingNotFound
	}
	if err != nil {
		return swarm.LandingRequest{}, err
	}

	const upd = `
UPDATE swarm_landing_queue
SET status = 'verifying', lander_id = $3, started_at = $4
WHERE workspace_id = $1 AND id = $2
RETURNING workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, lander_id, status, gate_summary, error_reason, created_at, started_at, finished_at`
	out, err := scanLanding(tx.QueryRow(ctx, upd, wsID, nextID, landerID, now))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return swarm.LandingRequest{}, swarm.ErrLandingSlotBusy
		}
		return swarm.LandingRequest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return swarm.LandingRequest{}, err
	}
	return out, nil
}

// Finish transitions a verifying landing owned by landerID to landed or rejected.
func (r *PgOrgLanderRepo) Finish(ctx context.Context, wsID, id, landerID string, nextStatus swarm.LandingStatus, gates swarm.LandingGateSummary, reason string, now time.Time) (swarm.LandingRequest, error) {
	gatesJSON, err := json.Marshal(gates)
	if err != nil {
		return swarm.LandingRequest{}, err
	}
	const q = `
UPDATE swarm_landing_queue
SET status = $4, gate_summary = $5, error_reason = $6, finished_at = $7
WHERE workspace_id = $1 AND id = $2 AND status = 'verifying' AND lander_id = $3
RETURNING workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, lander_id, status, gate_summary, error_reason, created_at, started_at, finished_at`
	out, err := scanLanding(r.pool.QueryRow(ctx, q, wsID, id, landerID, string(nextStatus), gatesJSON, reason, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return swarm.LandingRequest{}, swarm.ErrInvalidLandingTransition
	}
	return out, err
}

// GetByID fetches one landing request by (wsID, id).
func (r *PgOrgLanderRepo) GetByID(ctx context.Context, wsID, id string) (swarm.LandingRequest, bool, error) {
	const q = `
SELECT workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, lander_id, status, gate_summary, error_reason, created_at, started_at, finished_at
FROM swarm_landing_queue WHERE workspace_id = $1 AND id = $2`
	out, err := scanLanding(r.pool.QueryRow(ctx, q, wsID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return swarm.LandingRequest{}, false, nil
	}
	if err != nil {
		return swarm.LandingRequest{}, false, err
	}
	return out, true, nil
}

// List returns landing requests for wsID ordered chronologically.
func (r *PgOrgLanderRepo) List(ctx context.Context, wsID, targetBranch, status string) ([]swarm.LandingRequest, error) {
	const q = `
SELECT workspace_id, id, card_id, source_branch, target_branch, requested_by, claimed_role, lander_id, status, gate_summary, error_reason, created_at, started_at, finished_at
FROM swarm_landing_queue
WHERE workspace_id = $1
  AND ($2 = '' OR target_branch = $2)
  AND ($3 = '' OR status = $3)
ORDER BY created_at ASC, id ASC`
	rows, err := r.pool.Query(ctx, q, wsID, targetBranch, status)
	if err != nil {
		return nil, fmt.Errorf("pg_org_lander: list: %w", err)
	}
	defer rows.Close()
	out := make([]swarm.LandingRequest, 0)
	for rows.Next() {
		item, err := scanLanding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func scanLanding(s rowScanner) (swarm.LandingRequest, error) {
	var (
		out      swarm.LandingRequest
		role, st string
		gatesRaw []byte
	)
	if err := s.Scan(
		&out.WorkspaceID, &out.ID, &out.CardID, &out.SourceBranch, &out.TargetBranch,
		&out.RequestedBy, &role, &out.LanderID, &st, &gatesRaw, &out.ErrorReason,
		&out.CreatedAt, &out.StartedAt, &out.FinishedAt,
	); err != nil {
		return swarm.LandingRequest{}, err
	}
	out.ClaimedRole = swarm.OrgRole(role)
	out.Status = swarm.LandingStatus(st)
	if len(gatesRaw) > 0 {
		_ = json.Unmarshal(gatesRaw, &out.GateSummary)
	}
	return out, nil
}
