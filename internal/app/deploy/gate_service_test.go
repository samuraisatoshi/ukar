package depapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Note: fakeGateRepo and gateStoreKey are defined in pipeline_service_test.go
// (same package). fixedClock is defined in manifest_service_test.go.

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newGateSvc() (*GateService, *fakeGateRepo) {
	gr := newFakeGateRepo()
	svc := NewGateService(GatePorts{Gates: gr}, fixedClock{})
	return svc, gr
}

// openGate opens a gate and fails the test on error.
func openGate(t *testing.T, svc *GateService, pipeline string, stage deploy.Stage, name string) deploy.Gate {
	t.Helper()
	g, err := svc.Open(context.Background(), pipeline, stage, name)
	if err != nil {
		t.Fatalf("Open gate %q: %v", name, err)
	}
	return g
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestGateServiceOpen_CreatesPending(t *testing.T) {
	svc, gr := newGateSvc()
	ctx := context.Background()

	g, err := svc.Open(ctx, "pl-g01", deploy.StageDeploy, "smoke-test")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if g.Status != deploy.GateStatusPending {
		t.Errorf("expected pending status, got %q", g.Status)
	}
	if !g.Blocks() {
		t.Error("new gate must block")
	}
	// Verify persisted.
	if _, ok := gr.gates[gateStoreKey("pl-g01", deploy.StageDeploy, "smoke-test")]; !ok {
		t.Error("gate not persisted after Open")
	}
}

func TestGateServiceOpen_InvalidStage(t *testing.T) {
	svc, _ := newGateSvc()
	_, err := svc.Open(context.Background(), "pl-g02", deploy.Stage("bad-stage"), "gate")
	if err == nil {
		t.Fatal("expected error for invalid stage")
	}
}

func TestGateServicePass_SetsStatusAndTimestamp(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g03", deploy.StageDeploy, "unit-tests")

	got, err := svc.Pass(ctx, "pl-g03", deploy.StageDeploy, "unit-tests", "https://ci/report/42")
	if err != nil {
		t.Fatalf("Pass: %v", err)
	}
	if got.Status != deploy.GateStatusPassed {
		t.Errorf("expected passed, got %q", got.Status)
	}
	if got.Evidence != "https://ci/report/42" {
		t.Errorf("expected evidence URL, got %q", got.Evidence)
	}
	wantAt := fixedClock{}.Now()
	if got.ResolvedAt != wantAt {
		t.Errorf("ResolvedAt not stamped by clock: got %v, want %v", got.ResolvedAt, wantAt)
	}
	if got.Blocks() {
		t.Error("passed gate must not block")
	}
	if !got.IsResolved() {
		t.Error("passed gate must be resolved")
	}
}

func TestGateServiceFail_SetsStatusAndTimestamp(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g04", deploy.StageDeploy, "integration")

	got, err := svc.Fail(ctx, "pl-g04", deploy.StageDeploy, "integration", "test suite failed: 3 errors")
	if err != nil {
		t.Fatalf("Fail: %v", err)
	}
	if got.Status != deploy.GateStatusFailed {
		t.Errorf("expected failed, got %q", got.Status)
	}
	if got.ResolvedAt.IsZero() {
		t.Error("ResolvedAt must be set after Fail")
	}
	if !got.Blocks() {
		t.Error("failed gate must still block")
	}
}

func TestGateServiceSkip_SetsStatusAndTimestamp(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g05", deploy.StageVerify, "load-test")

	got, err := svc.Skip(ctx, "pl-g05", deploy.StageVerify, "load-test", "waived by release manager — see RFC-007")
	if err != nil {
		t.Fatalf("Skip: %v", err)
	}
	if got.Status != deploy.GateStatusSkipped {
		t.Errorf("expected skipped, got %q", got.Status)
	}
	if got.ResolvedAt.IsZero() {
		t.Error("ResolvedAt must be set after Skip")
	}
	if got.Blocks() {
		t.Error("skipped gate must not block")
	}
}

func TestGateServicePass_NotFound(t *testing.T) {
	svc, _ := newGateSvc()
	_, err := svc.Pass(context.Background(), "pl-missing", deploy.StageDeploy, "no-such-gate", "")
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Errorf("expected ErrNotFound for missing gate, got %v", err)
	}
}

func TestGateServiceList(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g06", deploy.StageDeploy, "gate-a")
	openGate(t, svc, "pl-g06", deploy.StageDeploy, "gate-b")
	// Gate for a different pipeline — must not appear.
	openGate(t, svc, "pl-other", deploy.StageDeploy, "gate-c")

	all, err := svc.List(ctx, "pl-g06")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("expected 2 gates for pl-g06, got %d", len(all))
	}
}

func TestGateServiceBlocking_OnlyBlockingGates(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g07", deploy.StageDeploy, "pending-gate") // pending → blocks
	openGate(t, svc, "pl-g07", deploy.StageDeploy, "passed-gate")
	_, _ = svc.Pass(ctx, "pl-g07", deploy.StageDeploy, "passed-gate", "ok")

	blocking, err := svc.Blocking(ctx, "pl-g07")
	if err != nil {
		t.Fatalf("Blocking: %v", err)
	}
	if len(blocking) != 1 {
		t.Errorf("expected 1 blocking gate, got %d", len(blocking))
	}
	if blocking[0].Name != "pending-gate" {
		t.Errorf("expected pending-gate to block, got %q", blocking[0].Name)
	}
}

func TestGateServiceBlocking_NoneWhenAllPassed(t *testing.T) {
	svc, _ := newGateSvc()
	ctx := context.Background()

	openGate(t, svc, "pl-g08", deploy.StageDeploy, "gate-x")
	_, _ = svc.Pass(ctx, "pl-g08", deploy.StageDeploy, "gate-x", "green")

	blocking, err := svc.Blocking(ctx, "pl-g08")
	if err != nil {
		t.Fatalf("Blocking: %v", err)
	}
	if len(blocking) != 0 {
		t.Errorf("expected no blocking gates after all passed, got %d", len(blocking))
	}
}
