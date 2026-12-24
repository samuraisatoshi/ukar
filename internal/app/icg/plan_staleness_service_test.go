package icgapp_test

import (
	"context"
	"errors"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

type fakePlanMover struct {
	moved []string // plan IDs moved, in call order
	err   error
}

func (f *fakePlanMover) Move(_ context.Context, _, _, id string, to icg.PlanStatus) (icg.ExecutionPlan, error) {
	if f.err != nil {
		return icg.ExecutionPlan{}, f.err
	}
	f.moved = append(f.moved, id)
	return icg.ExecutionPlan{ID: id, Status: to}, nil
}

func TestPlanStalenessService_InvalidateForEntity_OnlyMatchingActivePlans(t *testing.T) {
	store := newFakeStore()
	store.plans["icg-plan-a-dev"] = icg.ExecutionPlan{ID: "icg-plan-a-dev", Status: icg.PlanApproved, EntityRefs: []string{"e1", "e2"}}
	store.plans["icg-plan-b-dev"] = icg.ExecutionPlan{ID: "icg-plan-b-dev", Status: icg.PlanValidated, EntityRefs: []string{"e3"}}
	store.plans["icg-plan-c-dev"] = icg.ExecutionPlan{ID: "icg-plan-c-dev", Status: icg.PlanDraft, EntityRefs: []string{"e1"}} // draft: not "active"

	mover := &fakePlanMover{}
	svc := icgapp.NewPlanStalenessService(store, mover)

	if err := svc.InvalidateForEntity(context.Background(), testWorkspaceID, "e1"); err != nil {
		t.Fatalf("InvalidateForEntity() error = %v", err)
	}

	if len(mover.moved) != 1 || mover.moved[0] != "icg-plan-a-dev" {
		t.Errorf("moved = %v, want exactly [icg-plan-a-dev] (plan-b doesn't reference e1, plan-c is draft not active)", mover.moved)
	}
}

func TestPlanStalenessService_InvalidateForEdge(t *testing.T) {
	store := newFakeStore()
	store.plans["icg-plan-a-dev"] = icg.ExecutionPlan{ID: "icg-plan-a-dev", Status: icg.PlanCompiled, RelationRefs: []string{"edge1"}}

	mover := &fakePlanMover{}
	svc := icgapp.NewPlanStalenessService(store, mover)

	if err := svc.InvalidateForEdge(context.Background(), testWorkspaceID, "edge1"); err != nil {
		t.Fatalf("InvalidateForEdge() error = %v", err)
	}
	if len(mover.moved) != 1 {
		t.Errorf("moved = %v, want 1 plan invalidated", mover.moved)
	}
}

func TestPlanStalenessService_InvalidateForPolicy(t *testing.T) {
	store := newFakeStore()
	store.plans["icg-plan-a-dev"] = icg.ExecutionPlan{ID: "icg-plan-a-dev", Status: icg.PlanValidated, PolicyRefs: []string{"pol1"}}

	mover := &fakePlanMover{}
	svc := icgapp.NewPlanStalenessService(store, mover)

	if err := svc.InvalidateForPolicy(context.Background(), testWorkspaceID, "pol1"); err != nil {
		t.Fatalf("InvalidateForPolicy() error = %v", err)
	}
	if len(mover.moved) != 1 {
		t.Errorf("moved = %v, want 1 plan invalidated", mover.moved)
	}
}

func TestPlanStalenessService_NoMatchingPlans_NoOp(t *testing.T) {
	store := newFakeStore()
	store.plans["icg-plan-a-dev"] = icg.ExecutionPlan{ID: "icg-plan-a-dev", Status: icg.PlanApproved, EntityRefs: []string{"e1"}}

	mover := &fakePlanMover{}
	svc := icgapp.NewPlanStalenessService(store, mover)

	if err := svc.InvalidateForEntity(context.Background(), testWorkspaceID, "e-unrelated"); err != nil {
		t.Fatalf("InvalidateForEntity() error = %v", err)
	}
	if len(mover.moved) != 0 {
		t.Errorf("moved = %v, want none", mover.moved)
	}
}

func TestPlanStalenessService_MoverErrorPropagates(t *testing.T) {
	store := newFakeStore()
	store.plans["icg-plan-a-dev"] = icg.ExecutionPlan{ID: "icg-plan-a-dev", Status: icg.PlanApproved, EntityRefs: []string{"e1"}}

	boom := errors.New("boom")
	mover := &fakePlanMover{err: boom}
	svc := icgapp.NewPlanStalenessService(store, mover)

	if err := svc.InvalidateForEntity(context.Background(), testWorkspaceID, "e1"); !errors.Is(err, boom) {
		t.Errorf("InvalidateForEntity() error = %v, want wrapped %v", err, boom)
	}
}
