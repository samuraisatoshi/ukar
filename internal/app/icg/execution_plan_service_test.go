package icgapp_test

import (
	"context"
	"errors"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

type fakeGateChecker struct {
	result icg.GateCheckResult
	err    error
}

func (f fakeGateChecker) GateCheck(_ context.Context, _, _, _ string) (icg.GateCheckResult, error) {
	return f.result, f.err
}

type fakeComplianceEvaluator struct {
	report icgapp.EvalReport
	err    error
}

func (f fakeComplianceEvaluator) ComplianceEval(_ context.Context, _, _, _, _ string) (icgapp.EvalReport, error) {
	return f.report, f.err
}

func newPlanService(store *fakeStore, gate fakeGateChecker, compliance fakeComplianceEvaluator) *icgapp.ICGExecutionPlanService {
	return icgapp.NewICGExecutionPlanService(store, gate, compliance)
}

func TestICGExecutionPlanService_CreateAndMoveHappyPath(t *testing.T) {
	store := newFakeStore()
	gate := fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}
	compliance := fakeComplianceEvaluator{report: icgapp.EvalReport{Violations: 0}}
	svc := newPlanService(store, gate, compliance)
	ctx := context.Background()

	plan, err := svc.Create(ctx, testWorkspaceID, "competitor-discovery", "dev", []string{"e1"}, nil, nil)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if plan.ID != "icg-plan-competitor-discovery-dev" || plan.Status != icg.PlanDraft || plan.Version != 1 {
		t.Fatalf("unexpected created plan: %+v", plan)
	}

	plan, err = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanValidated)
	if err != nil {
		t.Fatalf("Move(draft->validated) error = %v", err)
	}
	if plan.Status != icg.PlanValidated || plan.Version != 2 {
		t.Fatalf("after Move(validated): %+v", plan)
	}

	plan, err = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanApproved)
	if err != nil {
		t.Fatalf("Move(validated->approved) error = %v", err)
	}
	if plan.Status != icg.PlanApproved || plan.Version != 3 {
		t.Fatalf("after Move(approved): %+v", plan)
	}
}

func TestICGExecutionPlanService_Move_InvalidTransitionRejected(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{}, fakeComplianceEvaluator{})
	ctx := context.Background()

	plan, err := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	// draft -> approved skips validated: must be rejected before any gate/
	// compliance call, with context (from/to) in the error.
	_, err = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanApproved)
	if !errors.Is(err, icg.ErrInvalidPlanTransition) {
		t.Fatalf("Move(draft->approved) error = %v, want ErrInvalidPlanTransition", err)
	}
	if err.Error() == icg.ErrInvalidPlanTransition.Error() {
		t.Error("error should carry from/to context, not be the bare sentinel")
	}
}

func TestICGExecutionPlanService_Move_GateClosedBlocksApproval(t *testing.T) {
	store := newFakeStore()
	gate := fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateClosed, Violations: []string{"drift detected"}}}
	svc := newPlanService(store, gate, fakeComplianceEvaluator{report: icgapp.EvalReport{Violations: 0}})
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, err := svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanValidated)
	if err != nil {
		t.Fatalf("Move(draft->validated) error = %v", err)
	}

	_, err = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanApproved)
	if !errors.Is(err, icg.ErrGateClosed) {
		t.Fatalf("Move(validated->approved) with closed gate: error = %v, want ErrGateClosed", err)
	}
}

func TestICGExecutionPlanService_Move_ComplianceViolationsBlockApproval(t *testing.T) {
	store := newFakeStore()
	gate := fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}
	compliance := fakeComplianceEvaluator{report: icgapp.EvalReport{Violations: 2}}
	svc := newPlanService(store, gate, compliance)
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanValidated)

	_, err := svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanApproved)
	if err == nil {
		t.Fatal("expected error when compliance reports violations, got nil")
	}
}

func TestICGExecutionPlanService_Move_InfraErrorNeverTreatedAsFailedGate(t *testing.T) {
	store := newFakeStore()
	boom := errors.New("boom: gate-check backend unreachable")
	gate := fakeGateChecker{err: boom}
	svc := newPlanService(store, gate, fakeComplianceEvaluator{})
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanValidated)

	_, err := svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanApproved)
	if err == nil {
		t.Fatal("expected error when gate-check itself fails, got nil")
	}
	if errors.Is(err, icg.ErrGateClosed) {
		t.Error("an infra error from GateCheck must never be reported as ErrGateClosed (reprovação)")
	}
	if !errors.Is(err, boom) {
		t.Errorf("error should wrap the underlying infra error, got %v", err)
	}
}

func TestICGExecutionPlanService_Move_VersionBumpsOnEveryTransition(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}, fakeComplianceEvaluator{})
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	if plan.Version != 1 {
		t.Fatalf("Create() version = %d, want 1", plan.Version)
	}
	plan, err := svc.Move(ctx, testWorkspaceID, "sess-1", plan.ID, icg.PlanValidated)
	if err != nil {
		t.Fatalf("Move() error = %v", err)
	}
	if plan.Version != 2 {
		t.Errorf("after one Move, version = %d, want 2", plan.Version)
	}

	persisted, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan() error = %v", err)
	}
	if persisted.Version != 2 || persisted.Status != icg.PlanValidated {
		t.Errorf("persisted plan = %+v, want version=2 status=validated", persisted)
	}
}

func TestICGExecutionPlanService_Move_PlanNotFound(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{}, fakeComplianceEvaluator{})

	_, err := svc.Move(context.Background(), testWorkspaceID, "sess-1", "icg-plan-missing-dev", icg.PlanValidated)
	if !errors.Is(err, icg.ErrPlanNotFound) {
		t.Fatalf("Move() on missing plan: error = %v, want ErrPlanNotFound", err)
	}
}

type fakeRunbookCompiler struct {
	calls []string // plan IDs passed to CompileAndPersist, in call order
	err   error
}

func (f *fakeRunbookCompiler) CompileAndPersist(_ context.Context, plan icg.ExecutionPlan) (icgapp.RunbookCompileResult, error) {
	if f.err != nil {
		return icgapp.RunbookCompileResult{}, f.err
	}
	f.calls = append(f.calls, plan.ID)
	return icgapp.RunbookCompileResult{RunbookID: plan.ID, Registered: true, Version: 1}, nil
}

func TestICGExecutionPlanService_Move_ApprovedToCompiled_InvokesRunbookCompilerWhenWired(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}, fakeComplianceEvaluator{})
	compiler := &fakeRunbookCompiler{}
	svc.SetRunbookCompiler(compiler)
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanValidated)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved)

	if _, err := svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanCompiled); err != nil {
		t.Fatalf("Move(approved->compiled) error = %v", err)
	}
	if len(compiler.calls) != 1 || compiler.calls[0] != plan.ID {
		t.Errorf("compiler.calls = %v, want exactly [%s]", compiler.calls, plan.ID)
	}
}

func TestICGExecutionPlanService_Move_ApprovedToCompiled_NilCompilerIsNoOp(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}, fakeComplianceEvaluator{})
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanValidated)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved)

	got, err := svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanCompiled)
	if err != nil {
		t.Fatalf("Move(approved->compiled) without a wired compiler: error = %v, want nil (incremental rollout)", err)
	}
	if got.Status != icg.PlanCompiled {
		t.Errorf("plan status = %s, want compiled", got.Status)
	}
}

func TestICGExecutionPlanService_Move_ApprovedToCompiled_CompilerErrorBlocksTransition(t *testing.T) {
	store := newFakeStore()
	svc := newPlanService(store, fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}}, fakeComplianceEvaluator{})
	boom := errors.New("boom: render failed")
	svc.SetRunbookCompiler(&fakeRunbookCompiler{err: boom})
	ctx := context.Background()

	plan, _ := svc.Create(ctx, testWorkspaceID, "scope1", "dev", nil, nil, nil)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanValidated)
	plan, _ = svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved)

	if _, err := svc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanCompiled); !errors.Is(err, boom) {
		t.Errorf("Move(approved->compiled) error = %v, want wrapped %v", err, boom)
	}

	persisted, _ := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if persisted.Status != icg.PlanApproved {
		t.Errorf("plan status = %s, want still approved (failed compile must not persist the transition)", persisted.Status)
	}
}
