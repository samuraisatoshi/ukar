package icgapp_test

import (
	"context"
	"errors"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

type fakeStepRenderer struct {
	steps []runbook.Step
	err   error
}

func (f fakeStepRenderer) Render(_ context.Context, _ icg.ExecutionPlan) ([]runbook.Step, error) {
	return f.steps, f.err
}

type fakeRunbookRegistry struct {
	runbooks map[string]runbook.Runbook
	showErr  error
	regErr   error
}

func newFakeRunbookRegistry() *fakeRunbookRegistry {
	return &fakeRunbookRegistry{runbooks: map[string]runbook.Runbook{}}
}

func (f *fakeRunbookRegistry) Show(_ context.Context, _, id string) (runbook.Runbook, error) {
	if f.showErr != nil {
		return runbook.Runbook{}, f.showErr
	}
	rb, ok := f.runbooks[id]
	if !ok {
		return runbook.Runbook{}, runbook.ErrRunbookNotFound
	}
	return rb, nil
}

func (f *fakeRunbookRegistry) Register(_ context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	if f.regErr != nil {
		return runbook.Runbook{}, f.regErr
	}
	existing, ok := f.runbooks[r.ID]
	r.Version = 1
	if ok {
		r.Version = existing.Version + 1
	}
	r.Active = true
	f.runbooks[r.ID] = r
	return r, nil
}

func defaultSteps() []runbook.Step {
	return []runbook.Step{{Description: "apply bucket", Command: "terraform apply", Target: runbook.TargetLocal}}
}

func TestRunbookBridge_FirstCompile_Registers(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	registry := newFakeRunbookRegistry()
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: defaultSteps()}, registry)

	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}
	res, err := bridge.CompileAndPersist(context.Background(), plan)
	if err != nil {
		t.Fatalf("CompileAndPersist() error = %v", err)
	}
	if !res.Registered || res.Version != 1 || res.RunbookID != plan.ID {
		t.Errorf("result = %+v, want Registered=true Version=1 RunbookID=%s", res, plan.ID)
	}
	stored := registry.runbooks[plan.ID]
	if stored.Type != runbook.TypeInfraProvision {
		t.Errorf("stored runbook Type = %s, want infra-provision", stored.Type)
	}
}

func TestRunbookBridge_RecompileUnchanged_IsNoOp(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	registry := newFakeRunbookRegistry()
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: defaultSteps()}, registry)
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}

	if _, err := bridge.CompileAndPersist(context.Background(), plan); err != nil {
		t.Fatalf("first compile: %v", err)
	}
	res, err := bridge.CompileAndPersist(context.Background(), plan)
	if err != nil {
		t.Fatalf("second compile: %v", err)
	}
	if res.Registered || res.Version != 1 {
		t.Errorf("recompile with identical steps: result = %+v, want Registered=false Version=1 (no-op)", res)
	}
}

func TestRunbookBridge_RecompileChanged_BumpsVersion(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	registry := newFakeRunbookRegistry()
	renderer := &fakeStepRenderer{steps: defaultSteps()}
	bridge := icgapp.NewRunbookBridgeService(store, renderer, registry)
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}

	if _, err := bridge.CompileAndPersist(context.Background(), plan); err != nil {
		t.Fatalf("first compile: %v", err)
	}
	renderer.steps = []runbook.Step{{Description: "apply bucket v2", Command: "terraform apply -var x=2", Target: runbook.TargetLocal}}
	res, err := bridge.CompileAndPersist(context.Background(), plan)
	if err != nil {
		t.Fatalf("second compile: %v", err)
	}
	if !res.Registered || res.Version != 2 {
		t.Errorf("recompile with changed steps: result = %+v, want Registered=true Version=2", res)
	}
}

func TestRunbookBridge_NoWorkspaceMapped_ReturnsExplicitError(t *testing.T) {
	store := newFakeStore()
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: defaultSteps()}, newFakeRunbookRegistry())
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", Scope: "scope1", Env: "prod"}

	_, err := bridge.CompileAndPersist(context.Background(), plan)
	if err == nil {
		t.Fatal("expected error when env has no workspace mapping, got nil")
	}
}

func TestRunbookBridge_TransientShowError_NeverTreatedAsNotFound(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	registry := newFakeRunbookRegistry()
	registry.showErr = errors.New("boom: db unavailable")
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: defaultSteps()}, registry)
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}

	_, err := bridge.CompileAndPersist(context.Background(), plan)
	if err == nil {
		t.Fatal("expected error propagated, got nil")
	}
	if _, registered := registry.runbooks[plan.ID]; registered {
		t.Error("a transient Show error must never fall through to Register")
	}
}

func TestRunbookBridge_ZeroSteps_IsError(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: nil}, newFakeRunbookRegistry())
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}

	if _, err := bridge.CompileAndPersist(context.Background(), plan); err == nil {
		t.Fatal("expected error for zero rendered steps, got nil")
	}
}

func TestRunbookBridge_NilRegistry_IsNoOpNotError(t *testing.T) {
	store := newFakeStore()
	_ = store.SetEnvWorkspace(context.Background(), "WS-1", "prod")
	bridge := icgapp.NewRunbookBridgeService(store, fakeStepRenderer{steps: defaultSteps()}, nil)
	plan := icg.ExecutionPlan{ID: "icg-plan-scope1-prod", WorkspaceID: "WS-1", Scope: "scope1", Env: "prod"}

	res, err := bridge.CompileAndPersist(context.Background(), plan)
	if err != nil {
		t.Fatalf("CompileAndPersist() with nil registry: error = %v", err)
	}
	if res.Registered {
		t.Error("nil registry must never report Registered=true")
	}
}
