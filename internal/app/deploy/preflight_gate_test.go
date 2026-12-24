package depapp

// preflight_gate_test.go — CD-DEPLOY-PREFLIGHT-CLOUD W2-03: the preflight
// outcome recorded as the canonical `preflight` gate blocks Promote until a
// green re-run updates it or an audited skip resolves it.

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func TestRecordPreflight_FailBlocksAndRerunClears(t *testing.T) {
	svc, gr := newGateSvc()
	ctx := context.Background()

	g, err := svc.RecordPreflight(ctx, "pl-pf-01", false, "fail: cloud-image")
	if err != nil {
		t.Fatalf("RecordPreflight(fail): %v", err)
	}
	if g.Status != deploy.GateStatusFailed || !g.Blocks() {
		t.Fatalf("gate = %+v, want failed+blocking", g)
	}
	if g.Evidence != "fail: cloud-image" {
		t.Errorf("evidence = %q", g.Evidence)
	}

	// Green re-run updates the SAME gate — no duplicate row, no stale block.
	g, err = svc.RecordPreflight(ctx, "pl-pf-01", true, "9 checks ok")
	if err != nil {
		t.Fatalf("RecordPreflight(ok): %v", err)
	}
	if g.Status != deploy.GateStatusPassed || g.Blocks() {
		t.Fatalf("gate after re-run = %+v, want passed", g)
	}
	if n := len(gr.gates); n != 1 {
		t.Errorf("gate rows = %d, want 1 (update, not duplicate)", n)
	}
}

func TestRecordPreflight_FailedGateBlocksPromote(t *testing.T) {
	ctx := context.Background()
	pr := newFakePipelineRepo()
	gr := newFakeGateRepo()
	pipelines := NewPipelineService(PipelinePorts{Pipelines: pr, Gates: gr}, fixedClock{})
	gates := NewGateService(GatePorts{Gates: gr}, fixedClock{})

	if _, err := pipelines.Init(ctx, "pl-pf-02", "core-api", "v1", deploy.EnvDev); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, err := gates.RecordPreflight(ctx, "pl-pf-02", false, "fail: cloud-secrets"); err != nil {
		t.Fatalf("RecordPreflight: %v", err)
	}

	if _, err := pipelines.Promote(ctx, "pl-pf-02"); !errors.Is(err, ErrGateBlocked) {
		t.Fatalf("Promote with failed preflight gate = %v, want ErrGateBlocked", err)
	}

	// Emergency path: audited skip (deploy_gate-skip) unblocks promotion.
	if _, err := gates.Skip(ctx, "pl-pf-02", deploy.StagePreflight, PreflightGateName, "waiver: incidente INC-42, aprovado por @oncall"); err != nil {
		t.Fatalf("Skip: %v", err)
	}
	if _, err := pipelines.Promote(ctx, "pl-pf-02"); err != nil {
		t.Fatalf("Promote after audited skip: %v", err)
	}
}

func TestRecordPreflight_PassedGateAllowsPromote(t *testing.T) {
	ctx := context.Background()
	pr := newFakePipelineRepo()
	gr := newFakeGateRepo()
	pipelines := NewPipelineService(PipelinePorts{Pipelines: pr, Gates: gr}, fixedClock{})
	gates := NewGateService(GatePorts{Gates: gr}, fixedClock{})

	if _, err := pipelines.Init(ctx, "pl-pf-03", "core-api", "v1", deploy.EnvDev); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, err := gates.RecordPreflight(ctx, "pl-pf-03", true, "9 checks ok"); err != nil {
		t.Fatalf("RecordPreflight: %v", err)
	}
	if _, err := pipelines.Promote(ctx, "pl-pf-03"); err != nil {
		t.Fatalf("Promote with passed preflight gate: %v", err)
	}
}
