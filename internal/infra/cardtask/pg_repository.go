// Package cardtask holds the PostgreSQL implementation of CardTaskRepository.
package cardtask

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// PgCardTaskRepository is the PostgreSQL implementation of domain.CardTaskRepository.
// It is workspace-bound (CD-741): card_tasks/card_task_contracts carry workspace_id
// and have composite PKs (id/task_id, workspace_id), so every read/write scopes to
// the repo's workspace to avoid cross-workspace CT-N collisions.
type PgCardTaskRepository struct {
	pool        *pgxpool.Pool
	workspaceID string
}

var _ domain.CardTaskRepository = (*PgCardTaskRepository)(nil)

// NewPgCardTaskRepository returns a repository bound to workspaceID. The caller
// must have already applied migration 0068_cardtask_composite_pk.
func NewPgCardTaskRepository(pool *pgxpool.Pool, workspaceID string) *PgCardTaskRepository {
	return &PgCardTaskRepository{pool: pool, workspaceID: workspaceID}
}

// Save persists a new CardTask and its contract in a single transaction.
func (r *PgCardTaskRepository) Save(ctx context.Context, t domain.CardTask) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cardtask.pg: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := insertTask(ctx, tx, t, r.workspaceID); err != nil {
		return err
	}
	if err := insertContract(ctx, tx, t.Contract, r.workspaceID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Update overwrites the mutable columns of an existing CardTask.
func (r *PgCardTaskRepository) Update(ctx context.Context, t domain.CardTask) error {
	const q = `
		UPDATE card_tasks
		   SET status                 = $2,
		       worktree_path          = $3,
		       validation_report      = $4,
		       started_at             = $5,
		       validated_at           = $6,
		       discarded_reason       = $7,
		       discarded_at           = $8,
		       consecutive_failures   = $9,
		       premise_check_required = $10,
		       active_premise_id      = $11,
		       failed_premise_id      = $12
		 WHERE id = $1 AND workspace_id = $13`
	tag, err := r.pool.Exec(ctx, q,
		t.ID, string(t.Status), t.WorktreePath, t.ValidationReport,
		nullTime(t.StartedAt), nullTime(t.ValidatedAt),
		t.DiscardedReason, nullTime(t.DiscardedAt),
		t.ConsecutiveFailures, t.PremiseCheckRequired, t.ActivePremiseID, t.FailedPremiseID,
		r.workspaceID,
	)
	if err != nil {
		return fmt.Errorf("cardtask.pg: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Get returns a CardTask by its task ID, loading its contract as well.
func (r *PgCardTaskRepository) Get(ctx context.Context, taskID string) (domain.CardTask, error) {
	const q = `
		SELECT t.id, t.card_id, t.status, t.worktree_path, t.validation_report,
		       t.created_at, t.started_at, t.validated_at, t.discarded_reason, t.discarded_at,
		       t.consecutive_failures, t.premise_check_required, t.active_premise_id, t.failed_premise_id,
		       c.card_summary, c.unit_type, c.unit_name,
		       c.preconditions, c.postconditions, c.invariants_ref,
		       c.acceptance_criteria, c.dependencies, c.allowed_tools, c.satisfies_criteria,
		       c.implements_rules, c.targets_capability, c.addresses_problems
		  FROM card_tasks t
		  JOIN card_task_contracts c ON c.task_id = t.id AND c.workspace_id = t.workspace_id
		 WHERE t.id = $1 AND t.workspace_id = $2`
	row := r.pool.QueryRow(ctx, q, taskID, r.workspaceID)
	t, err := scanTask(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CardTask{}, domain.ErrNotFound
		}
		return domain.CardTask{}, fmt.Errorf("cardtask.pg: get: %w", err)
	}
	return t, nil
}

// ListByCard returns all CardTasks for a parent card, ordered by creation time.
func (r *PgCardTaskRepository) ListByCard(ctx context.Context, cardID string) ([]domain.CardTask, error) {
	const q = `
		SELECT t.id, t.card_id, t.status, t.worktree_path, t.validation_report,
		       t.created_at, t.started_at, t.validated_at, t.discarded_reason, t.discarded_at,
		       t.consecutive_failures, t.premise_check_required, t.active_premise_id, t.failed_premise_id,
		       c.card_summary, c.unit_type, c.unit_name,
		       c.preconditions, c.postconditions, c.invariants_ref,
		       c.acceptance_criteria, c.dependencies, c.allowed_tools, c.satisfies_criteria,
		       c.implements_rules, c.targets_capability, c.addresses_problems
		  FROM card_tasks t
		  JOIN card_task_contracts c ON c.task_id = t.id AND c.workspace_id = t.workspace_id
		 WHERE t.card_id = $1 AND t.workspace_id = $2
		 ORDER BY t.created_at ASC`
	rows, err := r.pool.Query(ctx, q, cardID, r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("cardtask.pg: list-by-card: %w", err)
	}
	defer rows.Close()
	var out []domain.CardTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("cardtask.pg: list-by-card scan: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListByStatus returns every CardTask in this workspace currently in status,
// ordered by creation time ascending.
func (r *PgCardTaskRepository) ListByStatus(ctx context.Context, status domain.TaskStatus) ([]domain.CardTask, error) {
	const q = `
		SELECT t.id, t.card_id, t.status, t.worktree_path, t.validation_report,
		       t.created_at, t.started_at, t.validated_at, t.discarded_reason, t.discarded_at,
		       t.consecutive_failures, t.premise_check_required, t.active_premise_id, t.failed_premise_id,
		       c.card_summary, c.unit_type, c.unit_name,
		       c.preconditions, c.postconditions, c.invariants_ref,
		       c.acceptance_criteria, c.dependencies, c.allowed_tools, c.satisfies_criteria,
		       c.implements_rules, c.targets_capability, c.addresses_problems
		  FROM card_tasks t
		  JOIN card_task_contracts c ON c.task_id = t.id AND c.workspace_id = t.workspace_id
		 WHERE t.status = $1 AND t.workspace_id = $2
		 ORDER BY t.created_at ASC`
	rows, err := r.pool.Query(ctx, q, string(status), r.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("cardtask.pg: list-by-status: %w", err)
	}
	defer rows.Close()
	var out []domain.CardTask
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("cardtask.pg: list-by-status scan: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Delete removes a CardTask (cascade deletes its contract).
func (r *PgCardTaskRepository) Delete(ctx context.Context, taskID string) error {
	tag, err := r.pool.Exec(ctx, "DELETE FROM card_tasks WHERE id = $1 AND workspace_id = $2", taskID, r.workspaceID)
	if err != nil {
		return fmt.Errorf("cardtask.pg: delete: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AllValidated reports true when every CardTask for cardID has reached
// validated, integrated, or discarded status (i.e., none are still in
// progress) — discarded counts as resolved, not pending, so one abandoned
// task never blocks integrating the rest (CD-CARDTASK-DISCARDED-STATE).
func (r *PgCardTaskRepository) AllValidated(ctx context.Context, cardID string) (bool, error) {
	const q = `
		SELECT COUNT(*) FILTER (WHERE status NOT IN ('validated','integrated','discarded')) = 0
		  FROM card_tasks
		 WHERE card_id = $1 AND workspace_id = $2`

	var ok bool
	if err := r.pool.QueryRow(ctx, q, cardID, r.workspaceID).Scan(&ok); err != nil {
		return false, fmt.Errorf("cardtask.pg: all-validated: %w", err)
	}
	return ok, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

type scanner interface {
	Scan(dest ...any) error
}

func insertTask(ctx context.Context, tx pgx.Tx, t domain.CardTask, ws string) error {
	const q = `
		INSERT INTO card_tasks (id, card_id, workspace_id, status, worktree_path, validation_report, created_at, started_at, validated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	_, err := tx.Exec(ctx, q,
		t.ID, t.CardID, ws, string(t.Status), t.WorktreePath, t.ValidationReport,
		t.CreatedAt, nullTime(t.StartedAt), nullTime(t.ValidatedAt),
	)
	if err != nil {
		return fmt.Errorf("cardtask.pg: insert task: %w", mapDuplicate(err))
	}
	return nil
}

// mapDuplicate converts a Postgres unique_violation (23505) into the domain
// sentinel ErrDuplicate so the HTTP layer can answer 409 instead of an opaque
// 500 (CD-CARDTASK-DECOMPOSE-500). Any other error passes through unchanged.
func mapDuplicate(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domain.ErrDuplicate
	}
	return err
}

func insertContract(ctx context.Context, tx pgx.Tx, c domain.TaskContract, ws string) error {
	pre, _ := json.Marshal(c.Preconditions)
	post, _ := json.Marshal(c.Postconditions)
	inv, _ := json.Marshal(c.InvariantsRef)
	ac, _ := json.Marshal(c.AcceptanceCriteria)
	deps, _ := json.Marshal(c.Dependencies)
	tools, _ := json.Marshal(c.AllowedTools)
	sat, _ := json.Marshal(c.SatisfiesCriteria)
	implRules, _ := json.Marshal(c.ImplementsRules)
	addrProbs, _ := json.Marshal(c.AddressesProblems)
	const q = `
		INSERT INTO card_task_contracts
			(task_id, card_id, workspace_id, card_summary, unit_type, unit_name,
			 preconditions, postconditions, invariants_ref,
			 acceptance_criteria, dependencies, allowed_tools, satisfies_criteria,
			 implements_rules, targets_capability, addresses_problems)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`
	_, err := tx.Exec(ctx, q,
		c.TaskID, c.CardID, ws, c.CardSummary,
		string(c.Unit.Type), c.Unit.Name,
		pre, post, inv, ac, deps, tools, sat,
		implRules, c.TargetsCapability, addrProbs,
	)
	if err != nil {
		return fmt.Errorf("cardtask.pg: insert contract: %w", mapDuplicate(err))
	}
	return nil
}

func scanTask(s scanner) (domain.CardTask, error) {
	var (
		t                                    domain.CardTask
		status                               string
		unitType, unitName                   string
		startedAt, validatedAt, discardedAt  *time.Time
		discardedReason                      string
		pre, post, inv, ac, deps, tools, sat []byte
		implRules, addrProbs                 []byte
	)
	if err := s.Scan(
		&t.ID, &t.CardID, &status, &t.WorktreePath, &t.ValidationReport,
		&t.CreatedAt, &startedAt, &validatedAt, &discardedReason, &discardedAt,
		&t.ConsecutiveFailures, &t.PremiseCheckRequired, &t.ActivePremiseID, &t.FailedPremiseID,
		&t.Contract.CardSummary, &unitType, &unitName,
		&pre, &post, &inv, &ac, &deps, &tools, &sat,
		&implRules, &t.Contract.TargetsCapability, &addrProbs,
	); err != nil {
		return domain.CardTask{}, err
	}
	t.Status = domain.TaskStatus(status)
	t.Contract.TaskID = t.ID
	t.Contract.CardID = t.CardID
	t.Contract.Unit = domain.Unit{Type: domain.UnitType(unitType), Name: unitName}
	if startedAt != nil {
		t.StartedAt = *startedAt
	}
	if validatedAt != nil {
		t.ValidatedAt = *validatedAt
	}
	t.DiscardedReason = discardedReason
	if discardedAt != nil {
		t.DiscardedAt = *discardedAt
	}

	_ = json.Unmarshal(pre, &t.Contract.Preconditions)
	_ = json.Unmarshal(post, &t.Contract.Postconditions)
	_ = json.Unmarshal(inv, &t.Contract.InvariantsRef)
	_ = json.Unmarshal(ac, &t.Contract.AcceptanceCriteria)
	_ = json.Unmarshal(deps, &t.Contract.Dependencies)
	_ = json.Unmarshal(tools, &t.Contract.AllowedTools)
	_ = json.Unmarshal(sat, &t.Contract.SatisfiesCriteria)
	_ = json.Unmarshal(implRules, &t.Contract.ImplementsRules)
	_ = json.Unmarshal(addrProbs, &t.Contract.AddressesProblems)
	return t, nil
}

// nullTime converts a zero time.Time to nil (Postgres NULL) and a non-zero
// value to a pointer, matching the nullable TIMESTAMPTZ columns.
func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
