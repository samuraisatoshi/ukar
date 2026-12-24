package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// GateChecker is the narrow port ICGExecutionPlanService needs from the
// existing ICG gate-check surface (Service.GateCheck) — reused, never
// reimplemented.
type GateChecker interface {
	GateCheck(ctx context.Context, workspaceID, sessionID, env string) (icg.GateCheckResult, error)
}

// ComplianceEvaluator is the narrow port ICGExecutionPlanService needs from
// the existing ICG compliance surface (Service.ComplianceEval) — reused,
// never reimplemented.
type ComplianceEvaluator interface {
	ComplianceEval(ctx context.Context, workspaceID, sessionID, env, entityID string) (EvalReport, error)
}

// RunbookCompiler is the narrow port ICGExecutionPlanService needs to turn a
// compiled plan into a runbook — satisfied by *RunbookBridgeService.
type RunbookCompiler interface {
	CompileAndPersist(ctx context.Context, plan icg.ExecutionPlan) (RunbookCompileResult, error)
}

// ICGExecutionPlanService applies the ICGExecutionPlan FSM (internal/domain/icg
// planTransitions), stacking additional pre-conditions atop the structural
// CanTransitionPlan check — same pattern as kanban CardService.Move atop
// CanMove.
type ICGExecutionPlanService struct {
	store           icg.Store
	gates           GateChecker
	compliance      ComplianceEvaluator
	runbookCompiler RunbookCompiler
}

// NewICGExecutionPlanService wires a service. gates/compliance are ordinarily
// the existing *Service (GateCheck/ComplianceEval already implement these
// interfaces structurally).
func NewICGExecutionPlanService(store icg.Store, gates GateChecker, compliance ComplianceEvaluator) *ICGExecutionPlanService {
	return &ICGExecutionPlanService{store: store, gates: gates, compliance: compliance}
}

// SetRunbookCompiler wires the compiled→runbook bridge (CD-ICG-RUNBOOK-COMPILE-BRIDGE).
// nil is a deliberate incremental-rollout choice, not a bug: until this is
// wired (cmd/ukar-core, a later card), approved->compiled transitions
// normally without producing a runbook — the FSM and the runbook bridge are
// independently useful.
func (s *ICGExecutionPlanService) SetRunbookCompiler(rc RunbookCompiler) { s.runbookCompiler = rc }

// Create registers a new plan in PlanDraft status at version 1, id derived
// deterministically from scope+env (icg.ExecutionPlanID), scoped to workspaceID.
func (s *ICGExecutionPlanService) Create(ctx context.Context, workspaceID, scope, env string, entityRefs, relationRefs, policyRefs []string) (icg.ExecutionPlan, error) {
	if workspaceID == "" {
		return icg.ExecutionPlan{}, fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	plan := icg.ExecutionPlan{
		ID:           icg.ExecutionPlanID(scope, env),
		WorkspaceID:  workspaceID,
		Scope:        scope,
		Env:          env,
		Status:       icg.PlanDraft,
		Version:      1,
		EntityRefs:   entityRefs,
		RelationRefs: relationRefs,
		PolicyRefs:   policyRefs,
	}
	if err := s.store.CreateExecutionPlan(ctx, plan); err != nil {
		return icg.ExecutionPlan{}, fmt.Errorf("icg execution plan: create: %w", err)
	}
	return plan, nil
}

// Move transitions plan id (within workspaceID) from its current persisted
// status to `to`, enforcing the structural FSM plus any additional
// pre-conditions for that specific transition. sessionID is forwarded to
// GateCheck/ComplianceEval (same X-Ukar-Session-ID semantics as the rest of
// the ICG surface).
func (s *ICGExecutionPlanService) Move(ctx context.Context, workspaceID, sessionID, id string, to icg.PlanStatus) (icg.ExecutionPlan, error) {
	plan, err := s.store.GetExecutionPlan(ctx, workspaceID, id)
	if err != nil {
		return icg.ExecutionPlan{}, err
	}

	if !icg.CanTransitionPlan(plan.Status, to) {
		return icg.ExecutionPlan{}, fmt.Errorf("%w: %s -> %s", icg.ErrInvalidPlanTransition, plan.Status, to)
	}

	if plan.Status == icg.PlanValidated && to == icg.PlanApproved {
		if err := s.checkGateAndCompliance(ctx, workspaceID, sessionID, plan); err != nil {
			return icg.ExecutionPlan{}, err
		}
	}

	if plan.Status == icg.PlanApproved && to == icg.PlanCompiled && s.runbookCompiler != nil {
		if _, err := s.runbookCompiler.CompileAndPersist(ctx, plan); err != nil {
			return icg.ExecutionPlan{}, fmt.Errorf("icg execution plan: compile runbook: %w", err)
		}
	}

	expectedVersion := plan.Version
	plan.Status = to
	plan.Version++
	if err := s.store.SaveExecutionPlan(ctx, plan, expectedVersion); err != nil {
		return icg.ExecutionPlan{}, err
	}
	return plan, nil
}

// checkGateAndCompliance enforces the validated→approved pre-condition: the
// ICG gate for (workspaceID, plan.Env) must be open, and a compliance
// evaluation must report zero violations. Deliberately checks GateStatus
// directly rather than GateCheckResult.OK — OK also folds in whether THIS
// sessionID already completed the interactive graph-view/compliance-report
// checklist, a human-workflow signal that doesn't apply to an automated plan
// transition. An infra error from either call (timeout, 5xx) propagates
// as-is and is NEVER interpreted as a failed check — only an explicit
// negative verdict from the service blocks approval.
func (s *ICGExecutionPlanService) checkGateAndCompliance(ctx context.Context, workspaceID, sessionID string, plan icg.ExecutionPlan) error {
	gateResult, err := s.gates.GateCheck(ctx, workspaceID, sessionID, plan.Env)
	if err != nil {
		return fmt.Errorf("icg execution plan: gate check: %w", err)
	}
	if gateResult.GateStatus == icg.GateClosed {
		return fmt.Errorf("%w: env %s: %v", icg.ErrGateClosed, plan.Env, gateResult.Violations)
	}

	report, err := s.compliance.ComplianceEval(ctx, workspaceID, sessionID, plan.Env, "")
	if err != nil {
		return fmt.Errorf("icg execution plan: compliance eval: %w", err)
	}
	if report.Violations > 0 {
		return fmt.Errorf("icg execution plan: %d compliance violation(s) for env %s", report.Violations, plan.Env)
	}
	return nil
}
