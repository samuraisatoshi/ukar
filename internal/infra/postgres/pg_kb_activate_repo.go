package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

var _ kb.KBActivator = (*PgKBActivateRepo)(nil)

// PgKBActivateRepo runs Hebbian update transactions against the KB graph.
type PgKBActivateRepo struct {
	pool        *pgxpool.Pool
	workspaceID string
}

// NewPgKBActivateRepo returns a repo scoped to workspaceID and backed by pool.
func NewPgKBActivateRepo(pool *pgxpool.Pool, workspaceID string) *PgKBActivateRepo {
	return &PgKBActivateRepo{pool: pool, workspaceID: workspaceID}
}

// Activate runs the full Hebbian update as a single atomic transaction:
// logs the activation event, increments retrieval_count, adjusts confidence
// by outcome, flags low-success entries for review, and upserts CO_ACTIVATED
// links between all co-activated entry pairs.
func (r *PgKBActivateRepo) Activate(ctx context.Context, req kb.ActivateRequest) (kb.ActivateResult, error) {
	if len(req.KBEntryIDs) == 0 {
		return kb.ActivateResult{}, nil
	}
	switch req.Outcome {
	case "success", "overridden", "inconclusive":
	default:
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: invalid outcome %q (allowed: success|overridden|inconclusive)", req.Outcome)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// 1. Log activation event.
	_, err = tx.Exec(ctx, `
INSERT INTO kb_activation_log (id, session_id, card_id, kb_entry_ids, outcome, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`,
		uuid.NewString(), nilIfEmpty(req.SessionID), nilIfEmpty(req.CardID),
		req.KBEntryIDs, req.Outcome, time.Now().UTC(),
	)
	if err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: log: %w", err)
	}

	// 2. Fetch current confidence for change tracking.
	type kbConf struct{ id string; conf float32 }
	rows, err := tx.Query(ctx, `SELECT id, confidence FROM workspace_kb WHERE id = ANY($1)`, req.KBEntryIDs)
	if err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: fetch confidence: %w", err)
	}
	oldConf := make(map[string]float32, len(req.KBEntryIDs))
	for rows.Next() {
		var c kbConf
		if err := rows.Scan(&c.id, &c.conf); err == nil {
			oldConf[c.id] = c.conf
		}
	}
	rows.Close()

	// 3. retrieval_count++ for all entries.
	if _, err := tx.Exec(ctx, `
UPDATE workspace_kb SET retrieval_count = retrieval_count + 1
WHERE id = ANY($1)`, req.KBEntryIDs); err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: retrieval_count: %w", err)
	}

	// 4. Confidence update by outcome.
	switch req.Outcome {
	case "success":
		if _, err := tx.Exec(ctx, `
UPDATE workspace_kb SET
  confidence = LEAST(confidence + 0.05, 0.99),
  success_count = success_count + 1
WHERE id = ANY($1)`, req.KBEntryIDs); err != nil {
			return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: confidence success: %w", err)
		}
	case "overridden":
		if _, err := tx.Exec(ctx, `
UPDATE workspace_kb SET confidence = GREATEST(confidence - 0.10, 0.10)
WHERE id = ANY($1)`, req.KBEntryIDs); err != nil {
			return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: confidence overridden: %w", err)
		}
	}

	// 5. needs_review flag: entries with <30% success in 3+ retrievals.
	if _, err := tx.Exec(ctx, `
UPDATE workspace_kb SET needs_review = true
WHERE id = ANY($1)
  AND retrieval_count >= 3
  AND (success_count::float / retrieval_count) < 0.30
  AND needs_review = false`, req.KBEntryIDs); err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: needs_review: %w", err)
	}

	// 6. CO_ACTIVATED pairwise upsert.
	linksUpdated := 0
	for i := 0; i < len(req.KBEntryIDs); i++ {
		for j := i + 1; j < len(req.KBEntryIDs); j++ {
			src, tgt := req.KBEntryIDs[i], req.KBEntryIDs[j]
			tag, err := tx.Exec(ctx, `
INSERT INTO semantic_links
  (id, workspace_id, source_type, source_id, target_type, target_id,
   kind, weight, activation_count, created_at)
VALUES (gen_random_uuid(), $3, 'kb_entry', $1, 'kb_entry', $2, 'CO_ACTIVATED', 1.05, 1, NOW())
ON CONFLICT (workspace_id, source_type, source_id, target_type, target_id, kind)
DO UPDATE SET
  weight = LEAST(semantic_links.weight + 0.05, 2.0),
  activation_count = semantic_links.activation_count + 1`, src, tgt, r.workspaceID)
			if err != nil {
				return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: co_activated link %s→%s: %w", src, tgt, err)
			}
			linksUpdated += int(tag.RowsAffected())
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return kb.ActivateResult{}, fmt.Errorf("pg_kb_activate: commit: %w", err)
	}

	// Build confidence_changes from before/after (re-query not needed — compute from rules).
	var changes []kb.ConfidenceChange
	for _, id := range req.KBEntryIDs {
		old, ok := oldConf[id]
		if !ok {
			continue
		}
		var newConf float32
		switch req.Outcome {
		case "success":
			newConf = min32(old+0.05, 0.99)
		case "overridden":
			newConf = max32(old-0.10, 0.10)
		default:
			continue
		}
		if newConf != old {
			changes = append(changes, kb.ConfidenceChange{ID: id, Old: old, New: newConf})
		}
	}

	return kb.ActivateResult{
		Activated:         len(req.KBEntryIDs),
		LinksUpdated:      linksUpdated,
		ConfidenceChanges: changes,
	}, nil
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
