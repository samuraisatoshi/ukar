package postgres

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ---------------------------------------------------------------------------
// CardQuerier
// ---------------------------------------------------------------------------

// CountByStatus returns the number of cards in the given status for the
// repo's workspace. This backs WIP-limit enforcement.
func (r *PgCardRepo) CountByStatus(ctx context.Context, status kanban.CardStatus) (int, error) {
	const q = `SELECT COUNT(*) FROM kb_cards WHERE workspace_id=$1 AND status=$2`
	var n int
	if err := r.pool.QueryRow(ctx, q, r.workspaceID, string(status)).Scan(&n); err != nil {
		return 0, fmt.Errorf("pg_card_repo: count_by_status %q: %w", status, err)
	}
	return n, nil
}

// ByStatus returns the cards in the given status.
func (r *PgCardRepo) ByStatus(ctx context.Context, status kanban.CardStatus) ([]kanban.Card, error) {
	q := `SELECT ` + cardColumns + ` FROM kb_cards WHERE workspace_id=$1 AND status=$2 ORDER BY created_at`
	return r.queryCards(ctx, q, r.workspaceID, string(status))
}

// BySprint returns the cards assigned to the given sprint.
func (r *PgCardRepo) BySprint(ctx context.Context, sprintID string) ([]kanban.Card, error) {
	q := `SELECT ` + cardColumns + ` FROM kb_cards WHERE workspace_id=$1 AND sprint_id=$2 ORDER BY created_at`
	return r.queryCards(ctx, q, r.workspaceID, sprintID)
}

// ByEpic returns the cards assigned to the given epic.
func (r *PgCardRepo) ByEpic(ctx context.Context, epicID string) ([]kanban.Card, error) {
	q := `SELECT ` + cardColumns + ` FROM kb_cards WHERE workspace_id=$1 AND epic_id=$2 ORDER BY created_at`
	return r.queryCards(ctx, q, r.workspaceID, epicID)
}

// ---------------------------------------------------------------------------
// CardCriteriaWriter
// ---------------------------------------------------------------------------

// AddCriterion appends an unmet criterion at the next position for the card.
func (r *PgCardRepo) AddCriterion(ctx context.Context, id, description string) error {
	const q = `
INSERT INTO kb_criteria (card_id, workspace_id, position, description, met)
SELECT $1, $2, COALESCE(MAX(position)+1, 0), $3, FALSE
FROM kb_criteria WHERE card_id=$1 AND workspace_id=$2`
	if _, err := r.pool.Exec(ctx, q, id, r.workspaceID, description); err != nil {
		return fmt.Errorf("pg_card_repo: add_criterion id=%q: %w", id, err)
	}
	return nil
}

// MeetCriterion marks the criterion at the 0-based index as met. Returns
// kanban.ErrNotFound when no criterion exists at that position.
func (r *PgCardRepo) MeetCriterion(ctx context.Context, id string, index int) error {
	const q = `UPDATE kb_criteria SET met=TRUE WHERE card_id=$1 AND position=$2 AND workspace_id=$3`
	tag, err := r.pool.Exec(ctx, q, id, index, r.workspaceID)
	if err != nil {
		return fmt.Errorf("pg_card_repo: meet_criterion id=%q idx=%d: %w", id, index, err)
	}
	if tag.RowsAffected() == 0 {
		return kanban.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// CardLinkWriter
// ---------------------------------------------------------------------------

// AddDependency records that id depends on dependsOn (idempotent).
func (r *PgCardRepo) AddDependency(ctx context.Context, id, dependsOn string) error {
	return r.addLink(ctx, id, dependsOn, "depends_on")
}

// RemoveDependency removes a depends-on link (no-op if absent).
func (r *PgCardRepo) RemoveDependency(ctx context.Context, id, dependsOn string) error {
	return r.removeLink(ctx, id, dependsOn, "depends_on")
}

// AddBlock records that id blocks blocked (idempotent).
func (r *PgCardRepo) AddBlock(ctx context.Context, id, blocked string) error {
	return r.addLink(ctx, id, blocked, "blocks")
}

// RemoveBlock removes a blocks link (no-op if absent).
func (r *PgCardRepo) RemoveBlock(ctx context.Context, id, blocked string) error {
	return r.removeLink(ctx, id, blocked, "blocks")
}

func (r *PgCardRepo) addLink(ctx context.Context, id, target, relation string) error {
	const q = `
INSERT INTO kb_dependencies (card_id, workspace_id, target_id, relation)
VALUES ($1,$2,$3,$4) ON CONFLICT (workspace_id, card_id, target_id, relation) DO NOTHING`
	if _, err := r.pool.Exec(ctx, q, id, r.workspaceID, target, relation); err != nil {
		return fmt.Errorf("pg_card_repo: add_link %s id=%q target=%q: %w", relation, id, target, err)
	}
	return nil
}

func (r *PgCardRepo) removeLink(ctx context.Context, id, target, relation string) error {
	const q = `DELETE FROM kb_dependencies WHERE card_id=$1 AND target_id=$2 AND relation=$3 AND workspace_id=$4`
	if _, err := r.pool.Exec(ctx, q, id, target, relation, r.workspaceID); err != nil {
		return fmt.Errorf("pg_card_repo: remove_link %s id=%q target=%q: %w", relation, id, target, err)
	}
	return nil
}
