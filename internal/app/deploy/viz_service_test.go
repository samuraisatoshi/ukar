package depapp

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Note: fixedClock is defined in manifest_service_test.go (same package).

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newVizSvc() *VizService { return NewVizService() }

// pendingPipeline returns a fresh Pipeline in pending/preflight state.
func pendingPipeline() deploy.Pipeline {
	p, err := deploy.NewPipeline("pl-viz", "auth-svc", "v1.0", deploy.EnvDev)
	if err != nil {
		panic("pendingPipeline: " + err.Error())
	}
	return p
}

// promotedPipelineViz returns a Pipeline that has been advanced to promoted
// state using only domain methods and a fixed clock (no time.Now).
func promotedPipelineViz() deploy.Pipeline {
	p := pendingPipeline()
	at := fixedClock{}.Now()
	_ = p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusRunning,
		Stage:  deploy.StageDeploy,
		At:     at,
	})
	_ = p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusPromoted,
		Stage:  deploy.StageDone,
		At:     at,
	})
	return p
}

// ---------------------------------------------------------------------------
// PipelineTopology tests
// ---------------------------------------------------------------------------

func TestVizService_PipelineTopology_Header(t *testing.T) {
	v := newVizSvc()
	out := v.PipelineTopology(pendingPipeline())
	if !strings.HasPrefix(out, "graph LR\n") {
		t.Errorf("expected 'graph LR' header, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_ContainsAllStages(t *testing.T) {
	v := newVizSvc()
	out := v.PipelineTopology(pendingPipeline())
	for _, stage := range []string{"preflight", "deploy", "verify", "done"} {
		if !strings.Contains(out, stage) {
			t.Errorf("expected stage %q in output, got:\n%s", stage, out)
		}
	}
}

func TestVizService_PipelineTopology_PendingHighlightsCurrent(t *testing.T) {
	v := newVizSvc()
	// New pipeline: Stage=preflight, Status=pending → :::current
	out := v.PipelineTopology(pendingPipeline())
	if !strings.Contains(out, "preflight:::current") {
		t.Errorf("expected preflight:::current for pending pipeline, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_PromotedStatusClass(t *testing.T) {
	v := newVizSvc()
	out := v.PipelineTopology(promotedPipelineViz())
	// Stage=done, Status=promoted → done:::status_promoted
	if !strings.Contains(out, "done:::status_promoted") {
		t.Errorf("expected done:::status_promoted for promoted pipeline, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_FailedStatusClass(t *testing.T) {
	v := newVizSvc()
	p := pendingPipeline()
	at := fixedClock{}.Now()
	_ = p.ApplyEvent(deploy.PipelineEvent{Status: deploy.PipelineStatusRunning, Stage: deploy.StageDeploy, At: at})
	_ = p.ApplyEvent(deploy.PipelineEvent{Status: deploy.PipelineStatusFailed, Stage: deploy.StageDeploy, At: at})

	out := v.PipelineTopology(p)
	if !strings.Contains(out, "deploy:::status_failed") {
		t.Errorf("expected deploy:::status_failed for failed pipeline, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_HistoryNodesPresent(t *testing.T) {
	v := newVizSvc()
	p := pendingPipeline()
	at := fixedClock{}.Now()
	_ = p.ApplyEvent(deploy.PipelineEvent{
		Status: deploy.PipelineStatusRunning,
		Stage:  deploy.StageDeploy,
		At:     at,
	})

	out := v.PipelineTopology(p)
	if !strings.Contains(out, "H0") {
		t.Errorf("expected H0 history node in output, got:\n%s", out)
	}
	if !strings.Contains(out, "running@deploy") {
		t.Errorf("expected 'running@deploy' in history label, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_HistoryChainArrows(t *testing.T) {
	v := newVizSvc()
	out := v.PipelineTopology(promotedPipelineViz())
	// 2 history events → H0 -.-> H1
	if !strings.Contains(out, "H0") || !strings.Contains(out, "H1") {
		t.Errorf("expected H0 and H1 history nodes, got:\n%s", out)
	}
	if !strings.Contains(out, "-.->") {
		t.Errorf("expected dotted arrows in history chain, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_NoHistorySection(t *testing.T) {
	v := newVizSvc()
	// Fresh pipeline has empty history.
	out := v.PipelineTopology(pendingPipeline())
	if strings.Contains(out, "History") {
		t.Errorf("expected no History section for pipeline with no events, got:\n%s", out)
	}
}

func TestVizService_PipelineTopology_Deterministic(t *testing.T) {
	v := newVizSvc()
	p := promotedPipelineViz()
	out1 := v.PipelineTopology(p)
	out2 := v.PipelineTopology(p)
	if out1 != out2 {
		t.Errorf("PipelineTopology not deterministic:\nfirst:\n%s\nsecond:\n%s", out1, out2)
	}
}

func TestVizService_PipelineTopology_ClassDefsPresent(t *testing.T) {
	v := newVizSvc()
	out := v.PipelineTopology(pendingPipeline())
	if !strings.Contains(out, "classDef current") {
		t.Errorf("expected classDef current in output, got:\n%s", out)
	}
}

// ---------------------------------------------------------------------------
// GateDashboard tests
// ---------------------------------------------------------------------------

func TestVizService_GateDashboard_Header(t *testing.T) {
	v := newVizSvc()
	out := v.GateDashboard(nil)
	if !strings.HasPrefix(out, "graph TD\n") {
		t.Errorf("expected 'graph TD' header, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_EmptyYieldsValidDiagram(t *testing.T) {
	v := newVizSvc()
	out := v.GateDashboard(nil)
	if !strings.HasPrefix(out, "graph TD") {
		t.Errorf("expected graph TD for empty gates, got:\n%s", out)
	}
	if strings.Contains(out, "subgraph") {
		t.Errorf("empty GateDashboard must have no subgraphs, got:\n%s", out)
	}
	// Must still be a non-trivially valid diagram (has at least a placeholder node).
	if !strings.Contains(out, "empty") {
		t.Errorf("expected placeholder node for empty gates, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_PendingGateIsBlocking(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "smoke", Status: deploy.GateStatusPending}
	out := v.GateDashboard([]deploy.Gate{g})
	if !strings.Contains(out, ":::blocking") {
		t.Errorf("expected :::blocking for pending gate, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_FailedGateIsBlocking(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "integration", Status: deploy.GateStatusFailed}
	out := v.GateDashboard([]deploy.Gate{g})
	if !strings.Contains(out, ":::blocking") {
		t.Errorf("expected :::blocking for failed gate, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_PassedGateClass(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "build", Status: deploy.GateStatusPassed, Evidence: "green"}
	out := v.GateDashboard([]deploy.Gate{g})
	if !strings.Contains(out, ":::passed") {
		t.Errorf("expected :::passed for passed gate, got:\n%s", out)
	}
	if strings.Contains(out, ":::blocking") {
		t.Errorf("passed gate must not be :::blocking, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_SkippedGateClass(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageVerify, Name: "load-test", Status: deploy.GateStatusSkipped, Evidence: "waived by RM"}
	out := v.GateDashboard([]deploy.Gate{g})
	if !strings.Contains(out, ":::skipped") {
		t.Errorf("expected :::skipped for skipped gate, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_EvidenceIncluded(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "ci", Status: deploy.GateStatusPassed, Evidence: "https://ci/report/42"}
	out := v.GateDashboard([]deploy.Gate{g})
	if !strings.Contains(out, "https://ci/report/42") {
		t.Errorf("expected evidence URL in output, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_EscapesDoubleQuotesInEvidence(t *testing.T) {
	v := newVizSvc()
	// Evidence with literal double-quote must not break Mermaid label syntax.
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "gate", Status: deploy.GateStatusPassed, Evidence: `say "hello"`}
	out := v.GateDashboard([]deploy.Gate{g})
	// The raw `"hello"` (double-quoted) must not appear inside a label — it
	// should be converted to single-quotes.
	if strings.Contains(out, `"hello"`) {
		t.Errorf("unescaped double-quotes in Mermaid label would break rendering; got:\n%s", out)
	}
	// But the content must still appear (as 'hello').
	if !strings.Contains(out, "hello") {
		t.Errorf("evidence content must still be present after escaping, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_EscapesNewlinesInEvidence(t *testing.T) {
	v := newVizSvc()
	g := deploy.Gate{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "gate", Status: deploy.GateStatusPassed, Evidence: "line1\nline2"}
	out := v.GateDashboard([]deploy.Gate{g})
	// Raw newline must not appear inside label; replaced with <br/>.
	if strings.Contains(out, "line1\nline2") {
		t.Errorf("raw newline in evidence must be escaped as <br/>, got:\n%s", out)
	}
	if !strings.Contains(out, "line1") || !strings.Contains(out, "line2") {
		t.Errorf("evidence content must be present after newline escaping, got:\n%s", out)
	}
}

func TestVizService_GateDashboard_CanonicalStageOrder(t *testing.T) {
	v := newVizSvc()
	// Provide gates out of canonical order; verify rendered stage order.
	gates := []deploy.Gate{
		{Pipeline: "pl-1", Stage: deploy.StageVerify, Name: "z-check", Status: deploy.GateStatusPassed},
		{Pipeline: "pl-1", Stage: deploy.StagePreflight, Name: "a-check", Status: deploy.GateStatusPassed},
		{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "b-check", Status: deploy.GateStatusPassed},
	}
	out := v.GateDashboard(gates)
	prePos := strings.Index(out, "preflight")
	depPos := strings.Index(out, "deploy")
	verPos := strings.Index(out, "verify")
	if prePos < 0 || depPos < 0 || verPos < 0 {
		t.Fatalf("missing stage sections — preflight=%d deploy=%d verify=%d\noutput:\n%s", prePos, depPos, verPos, out)
	}
	if !(prePos < depPos && depPos < verPos) {
		t.Errorf("stages not in canonical order: preflight=%d deploy=%d verify=%d", prePos, depPos, verPos)
	}
}

func TestVizService_GateDashboard_Deterministic(t *testing.T) {
	v := newVizSvc()
	gates := []deploy.Gate{
		{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "z-gate", Status: deploy.GateStatusPassed},
		{Pipeline: "pl-1", Stage: deploy.StagePreflight, Name: "a-gate", Status: deploy.GateStatusPending},
		{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "a-gate", Status: deploy.GateStatusSkipped, Evidence: "waived"},
	}
	out1 := v.GateDashboard(gates)
	out2 := v.GateDashboard(gates)
	if out1 != out2 {
		t.Errorf("GateDashboard not deterministic:\nfirst:\n%s\nsecond:\n%s", out1, out2)
	}
}

func TestVizService_GateDashboard_SubgraphPerStage(t *testing.T) {
	v := newVizSvc()
	gates := []deploy.Gate{
		{Pipeline: "pl-1", Stage: deploy.StagePreflight, Name: "gate-a", Status: deploy.GateStatusPassed},
		{Pipeline: "pl-1", Stage: deploy.StageDeploy, Name: "gate-b", Status: deploy.GateStatusPassed},
	}
	out := v.GateDashboard(gates)
	// Two stages → two subgraphs.
	count := strings.Count(out, "subgraph")
	if count != 2 {
		t.Errorf("expected 2 subgraphs for 2 distinct stages, got %d\noutput:\n%s", count, out)
	}
}
