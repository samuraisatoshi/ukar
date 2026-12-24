package depapp

// run_ingest_service_test.go — CD-DEPLOY-RUNBOOK-EXECUTOR (W3): runs de
// runbook deployment alimentam o pipeline FSM + gate runbook-run; retry recai
// no MESMO pipeline.

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func newIngest() (*RunIngestService, *fakePipelineRepo, *fakeGateRepo) {
	pr := newFakePipelineRepo()
	gr := newFakeGateRepo()
	return NewRunIngestService(pr, gr, fixedClock{}), pr, gr
}

func TestIngestRun_SucceededPromotesAndPassesGate(t *testing.T) {
	svc, pr, gr := newIngest()
	p, err := svc.IngestRun(context.Background(), "rb-deploy-core-api-dev", "core-api", "v3", deploy.EnvDev,
		RunOutcome{RunID: "run-1", Succeeded: true})
	if err != nil {
		t.Fatalf("IngestRun: %v", err)
	}
	if p.Status != deploy.PipelineStatusPromoted {
		t.Fatalf("status = %s, want promoted", p.Status)
	}
	if got := pr.pipelines["rb-deploy-core-api-dev"]; got.Status != deploy.PipelineStatusPromoted {
		t.Fatalf("pipeline não persistido promoted: %+v", got)
	}
	g := gr.gates[gateStoreKey("rb-deploy-core-api-dev", deploy.StageDeploy, RunGateName)]
	if g.Status != deploy.GateStatusPassed {
		t.Fatalf("gate = %+v, want passed", g)
	}
}

func TestIngestRun_FailedRecordsLogPathAndRetrySameipeline(t *testing.T) {
	svc, pr, gr := newIngest()
	ctx := context.Background()

	p, err := svc.IngestRun(ctx, "rb-deploy-core-api-dev", "core-api", "v3", deploy.EnvDev,
		RunOutcome{RunID: "run-1", Succeeded: false, FailedStepDetail: "step 4 (local) exit=1 gcloud run deploy", FailedStepLog: "/tmp/runbook/run-1/step-4.log"})
	if err != nil {
		t.Fatalf("IngestRun(fail): %v", err)
	}
	if p.Status != deploy.PipelineStatusFailed {
		t.Fatalf("status = %s, want failed", p.Status)
	}
	g := gr.gates[gateStoreKey("rb-deploy-core-api-dev", deploy.StageDeploy, RunGateName)]
	if g.Status != deploy.GateStatusFailed || !strings.Contains(g.Evidence, "/tmp/runbook/run-1/step-4.log") {
		t.Fatalf("gate deve falhar com log_path na evidence: %+v", g)
	}

	// retry: MESMO pipeline volta a running e promove; gate atualiza p/ passed
	p, err = svc.IngestRun(ctx, "rb-deploy-core-api-dev", "core-api", "v3", deploy.EnvDev,
		RunOutcome{RunID: "run-2", Succeeded: true})
	if err != nil {
		t.Fatalf("IngestRun(retry): %v", err)
	}
	if p.Status != deploy.PipelineStatusPromoted {
		t.Fatalf("retry deve promover o mesmo pipeline; status=%s", p.Status)
	}
	if n := len(pr.pipelines); n != 1 {
		t.Fatalf("retry não pode duplicar pipeline: %d", n)
	}
	if g := gr.gates[gateStoreKey("rb-deploy-core-api-dev", deploy.StageDeploy, RunGateName)]; g.Status != deploy.GateStatusPassed {
		t.Fatalf("gate deve atualizar para passed no retry verde: %+v", g)
	}
}

func TestIngestRun_FailedAfterPromotedKeepsStatusRecordsGate(t *testing.T) {
	svc, pr, gr := newIngest()
	ctx := context.Background()
	_, _ = svc.IngestRun(ctx, "rb-x", "svc", "v1", deploy.EnvDev, RunOutcome{RunID: "r1", Succeeded: true})

	p, err := svc.IngestRun(ctx, "rb-x", "svc", "v1", deploy.EnvDev, RunOutcome{RunID: "r2", Succeeded: false, FailedStepLog: "/tmp/l"})
	if err != nil {
		t.Fatalf("IngestRun sobre promoted: %v", err)
	}
	if p.Status != deploy.PipelineStatusPromoted {
		t.Fatalf("FSM não regride promoted; got %s", p.Status)
	}
	if got := pr.pipelines["rb-x"]; got.Status != deploy.PipelineStatusPromoted {
		t.Fatalf("persistido deve seguir promoted: %+v", got)
	}
	if g := gr.gates[gateStoreKey("rb-x", deploy.StageDeploy, RunGateName)]; g.Status != deploy.GateStatusFailed {
		t.Fatalf("gate deve registrar o fail do run novo: %+v", g)
	}
}
