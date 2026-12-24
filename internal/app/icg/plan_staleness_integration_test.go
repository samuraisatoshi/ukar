package icgapp_test

import (
	"context"
	"errors"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// newStalenessTestSvc wires a real Service with a real PlanStalenessService
// (backed by a real ICGExecutionPlanService.Move) on a shared fakeStore —
// end-to-end verification of CD-ICG-PLAN-STALENESS-INVALIDATION without any
// mocking of the invalidation path itself.
func newStalenessTestSvc(t *testing.T) (*icgapp.Service, *icgapp.ICGExecutionPlanService, *importFakeStore) {
	t.Helper()
	store := newImportFakeStore()
	if err := store.UpsertEntityType(context.Background(), icg.EntityType{ID: "bucket"}); err != nil {
		t.Fatalf("UpsertEntityType: %v", err)
	}
	planSvc := icgapp.NewICGExecutionPlanService(store,
		fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}},
		fakeComplianceEvaluator{report: icgapp.EvalReport{Violations: 0}})
	staleness := icgapp.NewPlanStalenessService(store, planSvc)
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetPlanInvalidator(staleness)
	return svc, planSvc, store
}

// approvePlan drives a fresh plan referencing entityIDs all the way to
// approved (draft -> validated -> approved).
func approvePlan(t *testing.T, ctx context.Context, planSvc *icgapp.ICGExecutionPlanService, scope, env string, entityIDs []string) icg.ExecutionPlan {
	t.Helper()
	plan, err := planSvc.Create(ctx, testWorkspaceID, scope, env, entityIDs, nil, nil)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	plan, err = planSvc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanValidated)
	if err != nil {
		t.Fatalf("Move(validated) error = %v", err)
	}
	plan, err = planSvc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved)
	if err != nil {
		t.Fatalf("Move(approved) error = %v", err)
	}
	return plan
}

func TestStalenessIntegration_ReferencedEntityUpdate_MarksPlanStale(t *testing.T) {
	svc, planSvc, store := newStalenessTestSvc(t)
	ctx := context.Background()
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("RegisterEntity: %v", err)
	}
	plan := approvePlan(t, ctx, planSvc, "scope1", "prod", []string{"prod:bucket:b1"})

	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b1", icg.Entity{Name: "b1-renamed"}); err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}

	got, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan: %v", err)
	}
	if got.Status != icg.PlanStale {
		t.Errorf("plan status = %s, want stale", got.Status)
	}
}

func TestStalenessIntegration_UnrelatedEntityUpdate_NoEffect(t *testing.T) {
	svc, planSvc, store := newStalenessTestSvc(t)
	ctx := context.Background()
	for _, id := range []string{"prod:bucket:b1", "prod:bucket:b2"} {
		if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: id, WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: id}); err != nil {
			t.Fatalf("RegisterEntity(%s): %v", id, err)
		}
	}
	plan := approvePlan(t, ctx, planSvc, "scope1", "prod", []string{"prod:bucket:b1"})

	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b2", icg.Entity{Name: "b2-renamed"}); err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}

	got, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan: %v", err)
	}
	if got.Status != icg.PlanApproved {
		t.Errorf("plan status = %s, want approved (unrelated entity mutated, plan must stay untouched)", got.Status)
	}
}

func TestStalenessIntegration_DraftPlanUnaffected(t *testing.T) {
	svc, planSvc, store := newStalenessTestSvc(t)
	ctx := context.Background()
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("RegisterEntity: %v", err)
	}
	plan, err := planSvc.Create(ctx, testWorkspaceID, "scope1", "prod", []string{"prod:bucket:b1"}, nil, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b1", icg.Entity{Name: "b1-renamed"}); err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}

	got, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan: %v", err)
	}
	if got.Status != icg.PlanDraft {
		t.Errorf("plan status = %s, want draft (draft plans are not subject to invalidation)", got.Status)
	}
}

func TestStalenessIntegration_StalePlanCannotBeApproved(t *testing.T) {
	svc, planSvc, store := newStalenessTestSvc(t)
	ctx := context.Background()
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("RegisterEntity: %v", err)
	}
	plan := approvePlan(t, ctx, planSvc, "scope1", "prod", []string{"prod:bucket:b1"})

	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b1", icg.Entity{Name: "renamed"}); err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}
	got, _ := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if got.Status != icg.PlanStale {
		t.Fatalf("precondition failed: plan status = %s, want stale", got.Status)
	}

	if _, err := planSvc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved); !errors.Is(err, icg.ErrInvalidPlanTransition) {
		t.Errorf("Move(stale->approved) error = %v, want ErrInvalidPlanTransition", err)
	}
}

func TestStalenessIntegration_IdempotentUpdate_DoesNotInvalidate(t *testing.T) {
	svc, planSvc, store := newStalenessTestSvc(t)
	ctx := context.Background()
	if _, err := svc.RegisterEntity(ctx, icg.Entity{ID: "prod:bucket:b1", WorkspaceID: testWorkspaceID, TypeID: "bucket", Env: "prod", Name: "b1"}); err != nil {
		t.Fatalf("RegisterEntity: %v", err)
	}
	plan := approvePlan(t, ctx, planSvc, "scope1", "prod", []string{"prod:bucket:b1"})

	// Empty patch: UpdateEntity's merge leaves every field unchanged, so
	// Before/After snapshots are byte-identical (idempotent write).
	if _, err := svc.UpdateEntity(ctx, testWorkspaceID, "prod:bucket:b1", icg.Entity{}); err != nil {
		t.Fatalf("UpdateEntity: %v", err)
	}

	got, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan: %v", err)
	}
	if got.Status != icg.PlanApproved {
		t.Errorf("plan status = %s, want approved (idempotent write must not invalidate)", got.Status)
	}
}

func TestStalenessIntegration_PolicyMutation_MarksReferencingPlanStale(t *testing.T) {
	store := newFakeStore()
	planSvc := icgapp.NewICGExecutionPlanService(store,
		fakeGateChecker{result: icg.GateCheckResult{GateStatus: icg.GateOpen}},
		fakeComplianceEvaluator{report: icgapp.EvalReport{Violations: 0}})
	staleness := icgapp.NewPlanStalenessService(store, planSvc)
	svc := icgapp.NewService(store, &fakePolicyStore{})
	svc.SetPlanInvalidator(staleness)
	ctx := context.Background()
	if err := store.SetEnvWorkspace(ctx, testWorkspaceID, "prod"); err != nil {
		t.Fatalf("SetEnvWorkspace: %v", err)
	}

	plan, err := planSvc.Create(ctx, testWorkspaceID, "scope1", "prod", nil, nil, []string{"pol-1"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	plan, _ = planSvc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanValidated)
	plan, _ = planSvc.Move(ctx, testWorkspaceID, "sess", plan.ID, icg.PlanApproved)

	if err := svc.AddPolicy(ctx, icg.Policy{ID: "pol-1", Domain: "security", Severity: "high", Rule: []byte(`{}`)}); err != nil {
		t.Fatalf("AddPolicy: %v", err)
	}

	got, err := store.GetExecutionPlan(ctx, testWorkspaceID, plan.ID)
	if err != nil {
		t.Fatalf("GetExecutionPlan: %v", err)
	}
	if got.Status != icg.PlanStale {
		t.Errorf("plan status = %s, want stale after referenced policy mutated", got.Status)
	}
}
