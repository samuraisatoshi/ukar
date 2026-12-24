package depapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ---------------------------------------------------------------------------
// fakePipelineRepo — in-memory PipelineRepo implementation.
// ---------------------------------------------------------------------------

type fakePipelineRepo struct {
	pipelines map[string]deploy.Pipeline
}

// Compile-time conformance assertion.
var _ deploy.PipelineRepo = (*fakePipelineRepo)(nil)

func newFakePipelineRepo() *fakePipelineRepo {
	return &fakePipelineRepo{pipelines: map[string]deploy.Pipeline{}}
}

func (f *fakePipelineRepo) GetPipeline(_ context.Context, id string) (deploy.Pipeline, error) {
	p, ok := f.pipelines[id]
	if !ok {
		return deploy.Pipeline{}, deploy.ErrNotFound
	}
	return p, nil
}

func (f *fakePipelineRepo) SavePipeline(_ context.Context, p deploy.Pipeline) error {
	f.pipelines[p.ID] = p
	return nil
}

func (f *fakePipelineRepo) ListByService(_ context.Context, service string) ([]deploy.Pipeline, error) {
	out := make([]deploy.Pipeline, 0)
	for _, p := range f.pipelines {
		if p.Service == service {
			out = append(out, p)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// fakeGateRepo — in-memory GateRepo implementation.
// Defined here; used by gate_service_test.go as well (same package).
// ---------------------------------------------------------------------------

type fakeGateRepo struct {
	gates map[string]deploy.Gate // key: pipeline|stage|name
}

// Compile-time conformance assertion.
var _ deploy.GateRepo = (*fakeGateRepo)(nil)

func newFakeGateRepo() *fakeGateRepo {
	return &fakeGateRepo{gates: map[string]deploy.Gate{}}
}

func gateStoreKey(pipeline string, stage deploy.Stage, name string) string {
	return pipeline + "|" + string(stage) + "|" + name
}

func (f *fakeGateRepo) SaveGate(_ context.Context, g deploy.Gate) error {
	f.gates[gateStoreKey(g.Pipeline, g.Stage, g.Name)] = g
	return nil
}

func (f *fakeGateRepo) ListByPipeline(_ context.Context, pipelineID string) ([]deploy.Gate, error) {
	out := make([]deploy.Gate, 0)
	for _, g := range f.gates {
		if g.Pipeline == pipelineID {
			out = append(out, g)
		}
	}
	return out, nil
}

func (f *fakeGateRepo) ListByStage(_ context.Context, pipelineID string, stage deploy.Stage) ([]deploy.Gate, error) {
	out := make([]deploy.Gate, 0)
	for _, g := range f.gates {
		if g.Pipeline == pipelineID && g.Stage == stage {
			out = append(out, g)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newPipelineSvc() (*PipelineService, *fakePipelineRepo, *fakeGateRepo) {
	pr := newFakePipelineRepo()
	gr := newFakeGateRepo()
	svc := NewPipelineService(PipelinePorts{Pipelines: pr, Gates: gr}, fixedClock{})
	return svc, pr, gr
}

// makeFailedPipeline builds a pipeline already in the failed state and stores
// it in pr. Uses only domain methods — no time.Now.
func makeFailedPipeline(t *testing.T, pr *fakePipelineRepo) deploy.Pipeline {
	t.Helper()
	at := fixedClock{}.Now()
	p, err := deploy.NewPipeline("pl-fail", "svc", "v1.0", deploy.EnvDev)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ApplyEvent(deploy.PipelineEvent{Status: deploy.PipelineStatusRunning, Stage: deploy.StageDeploy, At: at}); err != nil {
		t.Fatal(err)
	}
	if err := p.ApplyEvent(deploy.PipelineEvent{Status: deploy.PipelineStatusFailed, Stage: deploy.StageDeploy, At: at}); err != nil {
		t.Fatal(err)
	}
	_ = pr.SavePipeline(context.Background(), p)
	return p
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestPipelineServiceInit(t *testing.T) {
	svc, pr, _ := newPipelineSvc()
	ctx := context.Background()

	p, err := svc.Init(ctx, "pl-001", "auth-svc", "v1.0.0", deploy.EnvDev)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if p.Status != deploy.PipelineStatusPending {
		t.Errorf("expected pending status, got %q", p.Status)
	}
	if _, ok := pr.pipelines["pl-001"]; !ok {
		t.Error("pipeline not persisted after Init")
	}
}

func TestPipelineServiceStatus(t *testing.T) {
	svc, _, _ := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-002", "svc", "v1", deploy.EnvDev)
	got, err := svc.Status(ctx, "pl-002")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if got.ID != "pl-002" {
		t.Errorf("Status returned wrong pipeline: %q", got.ID)
	}
}

func TestPipelineServicePromote_HappyPath(t *testing.T) {
	svc, pr, _ := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-003", "svc", "v1", deploy.EnvDev)

	got, err := svc.Promote(ctx, "pl-003")
	if err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if got.Status != deploy.PipelineStatusPromoted {
		t.Errorf("expected promoted, got %q", got.Status)
	}
	if got.Stage != deploy.StageDone {
		t.Errorf("expected stage done, got %q", got.Stage)
	}

	// History must contain 2 events: running + promoted.
	stored := pr.pipelines["pl-003"]
	if len(stored.History) != 2 {
		t.Errorf("expected 2 history events (running + promoted), got %d", len(stored.History))
	}
	if stored.History[0].Status != deploy.PipelineStatusRunning {
		t.Errorf("first event must be running, got %q", stored.History[0].Status)
	}
	if stored.History[1].Status != deploy.PipelineStatusPromoted {
		t.Errorf("second event must be promoted, got %q", stored.History[1].Status)
	}
}

func TestPipelineServicePromote_BlockedByPendingGate(t *testing.T) {
	svc, _, gr := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-004", "svc", "v1", deploy.EnvDev)

	// Open a gate in pending state (Blocks() returns true for pending).
	gate, _ := deploy.NewGate("pl-004", deploy.StageDeploy, "smoke-test")
	_ = gr.SaveGate(ctx, gate)

	_, err := svc.Promote(ctx, "pl-004")
	if !errors.Is(err, ErrGateBlocked) {
		t.Errorf("expected ErrGateBlocked for pending gate, got %v", err)
	}
}

func TestPipelineServicePromote_BlockedByFailedGate(t *testing.T) {
	svc, _, gr := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-005", "svc", "v1", deploy.EnvDev)

	// Insert a failed gate directly (Blocks() returns true for failed).
	gate := deploy.Gate{
		Pipeline: "pl-005",
		Stage:    deploy.StageDeploy,
		Name:     "integration-test",
		Status:   deploy.GateStatusFailed,
	}
	_ = gr.SaveGate(ctx, gate)

	_, err := svc.Promote(ctx, "pl-005")
	if !errors.Is(err, ErrGateBlocked) {
		t.Errorf("expected ErrGateBlocked for failed gate, got %v", err)
	}
}

func TestPipelineServicePromote_PassedGateDoesNotBlock(t *testing.T) {
	svc, _, gr := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-006", "svc", "v1", deploy.EnvDev)

	// Passed gate must NOT block.
	gate := deploy.Gate{
		Pipeline: "pl-006",
		Stage:    deploy.StageDeploy,
		Name:     "build-check",
		Status:   deploy.GateStatusPassed,
	}
	_ = gr.SaveGate(ctx, gate)

	got, err := svc.Promote(ctx, "pl-006")
	if err != nil {
		t.Fatalf("Promote with passed gate: %v", err)
	}
	if got.Status != deploy.PipelineStatusPromoted {
		t.Errorf("expected promoted, got %q", got.Status)
	}
}

func TestPipelineServiceRollback(t *testing.T) {
	svc, pr, _ := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-007", "svc", "v1", deploy.EnvDev)
	_, _ = svc.Promote(ctx, "pl-007")

	got, err := svc.Rollback(ctx, "pl-007")
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if got.Status != deploy.PipelineStatusRolledBack {
		t.Errorf("expected rolled_back, got %q", got.Status)
	}
	stored := pr.pipelines["pl-007"]
	if stored.Status != deploy.PipelineStatusRolledBack {
		t.Error("rolled-back status not persisted")
	}
}

func TestPipelineServiceRollback_InvalidTransition(t *testing.T) {
	svc, _, _ := newPipelineSvc()
	ctx := context.Background()

	// Pipeline in pending cannot be rolled back.
	_, _ = svc.Init(ctx, "pl-008", "svc", "v1", deploy.EnvDev)
	_, err := svc.Rollback(ctx, "pl-008")
	if !errors.Is(err, deploy.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition for pending→rolled_back, got %v", err)
	}
}

func TestPipelineServiceRetry(t *testing.T) {
	svc, pr, _ := newPipelineSvc()
	ctx := context.Background()

	makeFailedPipeline(t, pr)

	got, err := svc.Retry(ctx, "pl-fail")
	if err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if got.Status != deploy.PipelineStatusRunning {
		t.Errorf("Retry: expected running, got %q", got.Status)
	}
}

func TestPipelineServiceRetry_InvalidFromRunning(t *testing.T) {
	// Retry moves failed→running. A pipeline already in running cannot Retry
	// (running→running is not in the FSM table).
	svc, pr, _ := newPipelineSvc()
	ctx := context.Background()

	at := fixedClock{}.Now()
	p, err := deploy.NewPipeline("pl-009", "svc", "v1", deploy.EnvDev)
	if err != nil {
		t.Fatal(err)
	}
	// Advance to running via ApplyEvent (pending→running is valid).
	if err := p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusRunning,
		Stage:  deploy.StageDeploy,
		At:     at,
	}); err != nil {
		t.Fatal(err)
	}
	_ = pr.SavePipeline(ctx, p)

	_, err = svc.Retry(ctx, "pl-009")
	if !errors.Is(err, deploy.ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition for running→running (retry), got %v", err)
	}
}

func TestPipelineServiceHistory(t *testing.T) {
	svc, _, _ := newPipelineSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "pl-010", "svc", "v1", deploy.EnvDev)
	_, _ = svc.Promote(ctx, "pl-010")

	events, err := svc.History(ctx, "pl-010")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 history events, got %d", len(events))
	}
	// Timestamps must be set (from fixed clock, non-zero).
	for i, ev := range events {
		if ev.At.IsZero() {
			t.Errorf("event[%d] At timestamp is zero", i)
		}
	}
}

func TestPipelineServiceInit_NotFound(t *testing.T) {
	svc, _, _ := newPipelineSvc()
	_, err := svc.Status(context.Background(), "does-not-exist")
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}
