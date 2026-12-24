package icghttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	icghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/icg"
)

// stubICGSvc is a no-op ICGSvc that returns zero values — used for route registration tests only.
type stubICGSvc struct{}

func (s *stubICGSvc) RegisterEntityType(_ context.Context, _ icg.EntityType) error { return nil }
func (s *stubICGSvc) ListEntityTypes(_ context.Context) ([]icg.EntityType, error)  { return nil, nil }
func (s *stubICGSvc) RegisterRelationType(_ context.Context, _ icg.RelationType) error {
	return nil
}
func (s *stubICGSvc) ListRelationTypes(_ context.Context) ([]icg.RelationType, error) {
	return nil, nil
}
func (s *stubICGSvc) RegisterEntity(_ context.Context, _ icg.Entity) (icg.Entity, error) {
	return icg.Entity{}, nil
}
func (s *stubICGSvc) GetEntity(_ context.Context, _, _ string) (icg.Entity, error) {
	return icg.Entity{}, icg.ErrEntityNotFound
}
func (s *stubICGSvc) UpdateEntity(_ context.Context, _, _ string, _ icg.Entity) (icg.Entity, error) {
	return icg.Entity{}, icg.ErrEntityNotFound
}
func (s *stubICGSvc) ListEntities(_ context.Context, _, _, _ string, _ icg.ComplianceStatus) ([]icg.Entity, error) {
	return nil, nil
}
func (s *stubICGSvc) RemoveEntity(_ context.Context, _, _, _ string, _ bool) (icgapp.RemovalResult, error) {
	return icgapp.RemovalResult{}, nil
}
func (s *stubICGSvc) UnlinkEdge(_ context.Context, _, _, _ string) (icgapp.EdgeRef, error) {
	return icgapp.EdgeRef{}, nil
}
func (s *stubICGSvc) RetypeEntity(_ context.Context, _, _, _, _, _ string) (icgapp.RetypeResult, error) {
	return icgapp.RetypeResult{}, nil
}
func (s *stubICGSvc) RefreshEntityLiveStatus(_ context.Context, _, _ string) (icg.Entity, error) {
	return icg.Entity{}, nil
}
func (s *stubICGSvc) LinkEdge(_ context.Context, _ icg.Edge) (icg.Edge, error) {
	return icg.Edge{}, nil
}
func (s *stubICGSvc) GraphView(_ context.Context, _, _, _ string) (icg.Graph, error) {
	return icg.Graph{}, nil
}
func (s *stubICGSvc) GateCheck(_ context.Context, _, _, _ string) (icg.GateCheckResult, error) {
	return icg.GateCheckResult{OK: true, GateStatus: icg.GateOpen}, nil
}
func (s *stubICGSvc) GateOverride(_ context.Context, _, _, _, _ string) error { return nil }
func (s *stubICGSvc) AddPolicy(_ context.Context, _ icg.Policy) error         { return nil }
func (s *stubICGSvc) ListPolicies(_ context.Context, _ icg.PolicyDomain, _ icg.PolicySeverity, _ bool) ([]icg.Policy, error) {
	return nil, nil
}
func (s *stubICGSvc) DeactivatePolicy(_ context.Context, _ string) error { return nil }
func (s *stubICGSvc) ComplianceEval(_ context.Context, _, _, _, _ string) (icgapp.EvalReport, error) {
	return icgapp.EvalReport{}, nil
}
func (s *stubICGSvc) ComplianceReport(_ context.Context, _, _, _ string) (icgapp.GroupedReport, error) {
	return icgapp.GroupedReport{}, nil
}
func (s *stubICGSvc) GraphDiff(_ context.Context, _, _, _ string) (icgapp.GraphDiffResult, error) {
	return icgapp.GraphDiffResult{}, nil
}
func (s *stubICGSvc) ScheduleAssessment(_ context.Context, _, _ string, _ int, _ bool) (icg.Assessment, error) {
	return icg.Assessment{}, nil
}
func (s *stubICGSvc) AssessmentStatus(_ context.Context, _, _ string) (icg.Assessment, error) {
	return icg.Assessment{}, nil
}
func (s *stubICGSvc) ListGates(_ context.Context, _ string) ([]icg.Gate, error) { return nil, nil }
func (s *stubICGSvc) ImportFromState(_ context.Context, _, _, _, _ string, _ bool) (icgapp.ImportResult, error) {
	return icgapp.ImportResult{}, nil
}
func (s *stubICGSvc) Discover(_ context.Context, _, _, _, _ string, _ []string, _ bool) (icgapp.ImportResult, error) {
	return icgapp.ImportResult{}, nil
}
func (s *stubICGSvc) EntityHistory(_ context.Context, _, _ string, _ int, _ time.Time) ([]icg.EntityEvent, error) {
	return nil, nil
}
func (s *stubICGSvc) EdgeHistory(_ context.Context, _, _ string, _ int, _ time.Time) ([]icg.EntityEvent, error) {
	return nil, nil
}
func (s *stubICGSvc) LifecycleNext(_ context.Context, _, _, _ string, _ icgapp.DriftFacts) (icg.InfraAction, error) {
	return icg.InfraAction{}, nil
}

func (s *stubICGSvc) ResolveConfig(_ context.Context, _, _ string) (icg.Resolution, error) {
	return icg.Resolution{}, nil
}

func (s *stubICGSvc) LinkEnvWorkspace(_ context.Context, _, _ string) error { return nil }

func (s *stubICGSvc) ExportSnapshot(_ context.Context, _, _ string) (icg.PublishResult, error) {
	return icg.PublishResult{}, nil
}

func (s *stubICGSvc) RestoreSnapshotFromGit(_ context.Context, _, _ string, _ bool) (icgapp.RestoreResult, error) {
	return icgapp.RestoreResult{}, nil
}

// stubICGTemplateSvc is a no-op ICGTemplateSvc for route registration tests.
type stubICGTemplateSvc struct{}

func (s *stubICGTemplateSvc) RegisterTemplate(_ context.Context, _, _, _ string) (icg.Template, error) {
	return icg.Template{}, nil
}
func (s *stubICGTemplateSvc) RenderTemplate(_ context.Context, _, _, _ string) (string, error) {
	return "", nil
}
func (s *stubICGTemplateSvc) ListTemplates(_ context.Context) ([]icg.Template, error) {
	return nil, nil
}

// stubICGCodegenSvc is a no-op ICGCodegenSvc for route registration tests.
type stubICGCodegenSvc struct{}

func (s *stubICGCodegenSvc) CompileCodegen(_ context.Context, _, _, _ string, _ []string, _ string) (icgapp.CompileResult, error) {
	return icgapp.CompileResult{}, nil
}
func (s *stubICGCodegenSvc) PreviewCodegen(_ context.Context, _, _ string, _ []string) (map[string]string, error) {
	return nil, nil
}

// stubICGPlanSvc is a no-op ICGPlanSvc for route registration tests.
type stubICGPlanSvc struct{}

func (s *stubICGPlanSvc) PlanCodegen(_ context.Context, _, _, _ string, _ bool, _ int) (icgapp.PlanResult, error) {
	return icgapp.PlanResult{}, nil
}

// stubICGDeployScriptSvc is a no-op ICGDeployScriptSvc for route registration tests.
type stubICGDeployScriptSvc struct{}

func (s *stubICGDeployScriptSvc) DeployScriptGen(_ context.Context, _, _ string, _ icgapp.DeployFormat) (icgapp.DeployScriptResult, error) {
	return icgapp.DeployScriptResult{}, nil
}

// stubICGGraphTestSvc is a no-op ICGGraphTestSvc for route registration tests.
type stubICGGraphTestSvc struct{}

func (s *stubICGGraphTestSvc) TestGraph(_ context.Context, _, _ string) (icgapp.GraphTestResult, error) {
	return icgapp.GraphTestResult{}, nil
}

// stubICGGeneratedTestSvc is a no-op ICGGeneratedTestSvc for route registration tests.
type stubICGGeneratedTestSvc struct{}

func (s *stubICGGeneratedTestSvc) TestGenerated(_ context.Context, _, _ string) (icgapp.GeneratedTestResult, error) {
	return icgapp.GeneratedTestResult{Valid: true}, nil
}

// stubICGDriftSvc is a no-op ICGDriftSvc for route registration tests.
type stubICGDriftSvc struct{}

func (s *stubICGDriftSvc) TestDrift(_ context.Context, _, _ string, _ []string) (icgapp.DriftResult, error) {
	return icgapp.DriftResult{}, nil
}

// stubICGPolicyTestSvc is a no-op ICGPolicyTestSvc for route registration tests.
type stubICGPolicyTestSvc struct{}

func (s *stubICGPolicyTestSvc) TestPolicy(_ context.Context, _ string, _ icgapp.PolicyFixture) (icgapp.PolicyTestResult, error) {
	return icgapp.PolicyTestResult{Result: "pass"}, nil
}
func (s *stubICGPolicyTestSvc) TestPolicyAll(_ context.Context) (icgapp.PolicyTestSummary, error) {
	return icgapp.PolicyTestSummary{}, nil
}
func (s *stubICGPolicyTestSvc) FixtureSave(_ context.Context, _, _, _ string, _ icgapp.PolicyFixture) error {
	return nil
}
func (s *stubICGPolicyTestSvc) FixtureList(_ context.Context) ([]icgapp.SavedFixtureMeta, error) {
	return nil, nil
}

// W2Tools lists the 6 compliance and policy tools introduced in W2.

var W2Tools = []string{
	"/tools/icg.policy-add",
	"/tools/icg.policy-list",
	"/tools/icg.policy-deactivate",
	"/tools/icg.compliance-eval",
	"/tools/icg.compliance-report",
	"/tools/icg.diff",
}

// W3Tools lists the tools introduced in W3-1 and W3-3.
var W3Tools = []string{
	"/tools/icg.assess-schedule",
	"/tools/icg.assess-status",
	"/tools/icg.gate-list",
}

// W4Tools lists the 3 template engine tools introduced in W4-1.
var W4Tools = []string{
	"/tools/icg.template-register",
	"/tools/icg.template-render",
	"/tools/icg.template-list",
}

// W42Tools lists the 2 codegen tools introduced in W4-2.
var W42Tools = []string{
	"/tools/icg.codegen-compile",
	"/tools/icg.codegen-preview",
}

// W43Tools lists the 1 plan tool introduced in W4-3.
var W43Tools = []string{
	"/tools/icg.plan",
}

// W44Tools lists the 1 deploy-script-gen tool introduced in W4-4.
var W44Tools = []string{
	"/tools/icg.deploy-script-gen",
}

// W51Tools lists the 1 test-graph tool introduced in W5-1.
var W51Tools = []string{
	"/tools/icg.test-graph",
}

// W52Tools lists the 1 test-generated tool introduced in W5-2.
var W52Tools = []string{
	"/tools/icg.test-generated",
}

// W53Tools lists the 1 test-drift tool introduced in W5-3.
var W53Tools = []string{
	"/tools/icg.test-drift",
}

// W54Tools lists the 3 policy-test tools introduced in W5-4.
var W54Tools = []string{
	"/tools/icg.test-policy",
	"/tools/icg.fixture-save",
	"/tools/icg.fixture-list",
}

// AllICGTools is the full set of 33 ICG routes (W1 + W2 + W3 + W4 + W5-1 + W5-2 + W5-3 + W5-4).

var AllICGTools = []string{
	// W1 — 11 tools
	"/tools/icg.type-register",
	"/tools/icg.type-list",
	"/tools/icg.relation-register",
	"/tools/icg.relation-list",
	"/tools/icg.entity-register",
	"/tools/icg.entity-get",
	"/tools/icg.entity-update",
	"/tools/icg.entity-list",
	"/tools/icg.edge-link",
	"/tools/icg.graph-view",
	"/tools/icg.gate-check",
	// W2 — 6 tools
	"/tools/icg.policy-add",
	"/tools/icg.policy-list",
	"/tools/icg.policy-deactivate",
	"/tools/icg.compliance-eval",
	"/tools/icg.compliance-report",
	"/tools/icg.diff",
	// W3-1 — 2 tools
	"/tools/icg.assess-schedule",
	"/tools/icg.assess-status",
	// W3-3 — 1 tool
	"/tools/icg.gate-list",
	// W4-1 — 3 tools
	"/tools/icg.template-register",
	"/tools/icg.template-render",
	"/tools/icg.template-list",
	// W4-2 — 2 tools
	"/tools/icg.codegen-compile",
	"/tools/icg.codegen-preview",
	// W4-3 — 1 tool
	"/tools/icg.plan",
	// W4-4 — 1 tool
	"/tools/icg.deploy-script-gen",
	// W5-1 — 1 tool
	"/tools/icg.test-graph",
	// W5-2 — 1 tool
	"/tools/icg.test-generated",
	// W5-3 — 1 tool
	"/tools/icg.test-drift",
	// W5-4 — 3 tools
	"/tools/icg.test-policy",
	"/tools/icg.fixture-save",
	"/tools/icg.fixture-list",
}

// TestICGHandler_W2ToolsRegistered verifies all 6 W2 tools are registered (not 404).
func TestICGHandler_W2ToolsRegistered(t *testing.T) {
	mux := http.NewServeMux()
	h := icghttp.NewICGHandlers(&stubICGSvc{}, "test-ws")
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range W2Tools {
		body, _ := json.Marshal(map[string]any{})
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("request to %s failed: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			t.Errorf("W2 tool %s returned 404 — not registered", path)
		}
	}
}

// TestICGHandler_TotalToolCount asserts total ICG route count is 33 (W1+W2+W3+W4+W5-1/2/3/4).
func TestICGHandler_TotalToolCount(t *testing.T) {
	const wantCount = 33

	if len(AllICGTools) != wantCount {
		t.Fatalf("AllICGTools slice has %d entries, expected %d — update the slice", len(AllICGTools), wantCount)
	}

	mux := http.NewServeMux()
	h := icghttp.NewICGHandlers(&stubICGSvc{}, "test-ws")
	h.Register(mux)
	th := icghttp.NewICGTemplateHandlers(&stubICGTemplateSvc{}, "test-ws")
	th.Register(mux)
	ch := icghttp.NewICGCodegenHandlers(&stubICGCodegenSvc{}, "test-ws")
	ch.Register(mux)
	ph := icghttp.NewICGPlanHandlers(&stubICGPlanSvc{}, "test-ws")
	ph.Register(mux)
	dsh := icghttp.NewICGDeployScriptHandlers(&stubICGDeployScriptSvc{}, "test-ws")
	dsh.Register(mux)
	gth := icghttp.NewICGGraphTestHandlers(&stubICGGraphTestSvc{}, "test-ws")
	gth.Register(mux)
	gth2 := icghttp.NewICGGeneratedTestHandlers(&stubICGGeneratedTestSvc{}, "test-ws")
	gth2.Register(mux)
	dh := icghttp.NewICGDriftHandlers(&stubICGDriftSvc{}, "test-ws")
	dh.Register(mux)
	pth := icghttp.NewICGPolicyTestHandlers(&stubICGPolicyTestSvc{})
	pth.Register(mux)

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	for _, path := range AllICGTools {
		body, _ := json.Marshal(map[string]any{})
		resp, err := client.Post(srv.URL+path, "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("request to %s failed: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			t.Errorf("tool %s returned 404 — missing from handler registration", path)
		}
	}
}
