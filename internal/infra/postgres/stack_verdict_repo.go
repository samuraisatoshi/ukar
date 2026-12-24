package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// PgStackVerdictRepo implements kanban.StackVerdictRepo over PostgreSQL.
type PgStackVerdictRepo struct {
	pool *pgxpool.Pool
}

// NewPgStackVerdictRepo constructs a PgStackVerdictRepo backed by pool.
func NewPgStackVerdictRepo(pool *pgxpool.Pool) *PgStackVerdictRepo {
	return &PgStackVerdictRepo{pool: pool}
}

// Save inserts a validated StackVerdict row scoped to v.WorkspaceID.
func (r *PgStackVerdictRepo) Save(ctx context.Context, v kanban.StackVerdict) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO kanban_stack_verdicts (
			id, workspace_id, card_id, commit_sha, patch_id,
			author_id, judge_id, author_vendor, judge_vendor,
			verdict, live_proof, evidence_ref, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		v.ID, v.WorkspaceID, v.CardID, v.CommitSHA, v.PatchID,
		v.AuthorID, v.JudgeID, v.AuthorVendor, v.JudgeVendor,
		string(v.Verdict), v.LiveProof, v.EvidenceRef, v.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("postgres: save stack verdict: %w", err)
	}
	return nil
}

// LatestByPatchIDs returns the most recent verdict per patch_id in workspaceID.
func (r *PgStackVerdictRepo) LatestByPatchIDs(ctx context.Context, workspaceID string, patchIDs []string) (map[string]kanban.StackVerdict, error) {
	out := make(map[string]kanban.StackVerdict)
	if len(patchIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (patch_id)
			id, workspace_id, card_id, commit_sha, patch_id,
			author_id, judge_id, author_vendor, judge_vendor,
			verdict, live_proof, evidence_ref, created_at
		FROM kanban_stack_verdicts
		WHERE workspace_id = $1 AND patch_id = ANY($2)
		ORDER BY patch_id, created_at DESC, id DESC`,
		workspaceID, patchIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres: query stack verdicts: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var v kanban.StackVerdict
		var status string
		if err := rows.Scan(
			&v.ID, &v.WorkspaceID, &v.CardID, &v.CommitSHA, &v.PatchID,
			&v.AuthorID, &v.JudgeID, &v.AuthorVendor, &v.JudgeVendor,
			&status, &v.LiveProof, &v.EvidenceRef, &v.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres: scan stack verdict: %w", err)
		}
		v.Verdict = kanban.VerdictStatus(status)
		out[v.PatchID] = v
	}
	return out, rows.Err()
}
