package deployhttp

// reveng_scope_test.go — deploy.reverse-engineer must audit the manifests of the
// request's GOVERNANCE scope (component→orchestrator via GovernanceScoper), not
// the boot workspace and not the raw header (CD-DEPLOY-REVENG-WS-SCOPE; same
// class as CD-1238). The requestor is forwarded for the EP-117 read filter.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

type fakeRevEng struct{ calls *int }

func (f fakeRevEng) Audit(context.Context, string, string, deploy.Env) (deploy.ReverseEngineerReport, error) {
	if f.calls != nil {
		*f.calls++
	}
	return deploy.ReverseEngineerReport{Ok: true}, nil
}

func (f fakeRevEng) AuditOne(ctx context.Context, project, region string, env deploy.Env, _ string) (deploy.ReverseEngineerReport, error) {
	return f.Audit(ctx, project, region, env)
}

func (f fakeRevEng) ReconcileToGraph(context.Context, string, string, deploy.Env) (deploy.ReconcileGraphResult, error) {
	if f.calls != nil {
		*f.calls++
	}
	return deploy.ReconcileGraphResult{}, nil
}

// A component request must hand the factory the GOVERNANCE scope (orchestrator),
// with the raw requestor preserved for the read filter. A mutation that resolves
// the scope from the raw header (the CD-1238 bug) fails this test.
func TestReverseEngineer_ResolvesGovernanceScope(t *testing.T) {
	var gotRequestor, gotScope string
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID: "UKAR",
		Workspaces:      scopeSpyScoper{mapping: map[string]string{"COMP": "ORCH"}},
		ReverseEngineer: fakeRevEng{}, // boot fallback must NOT win when factory is set
		ReverseEngineerFactory: func(requestor, scope string) DeployReverseEngineerSvc {
			gotRequestor, gotScope = requestor, scope
			return fakeRevEng{}
		},
	}}
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.reverse-engineer", nil)
	req.Header.Set("X-Ukar-Workspace", "COMP")

	if svc := h.reverseEngineer(req); svc == nil {
		t.Fatal("reverseEngineer returned nil with a factory set")
	}
	if gotScope != "ORCH" {
		t.Fatalf("factory must receive the governance scope, got %q want ORCH", gotScope)
	}
	if gotRequestor != "COMP" {
		t.Fatalf("factory must receive the raw requestor for the read filter, got %q want COMP", gotRequestor)
	}
}

func TestReverseEngineer_HeaderlessFallsBackToBoot(t *testing.T) {
	var gotRequestor, gotScope string
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID: "UKAR",
		ReverseEngineerFactory: func(requestor, scope string) DeployReverseEngineerSvc {
			gotRequestor, gotScope = requestor, scope
			return fakeRevEng{}
		},
	}}
	_ = h.reverseEngineer(httptest.NewRequest(http.MethodPost, "/x", nil))
	if gotRequestor != "UKAR" || gotScope != "UKAR" {
		t.Fatalf("headerless request must fall back to boot workspace, got requestor=%q scope=%q", gotRequestor, gotScope)
	}
}

// Legacy boot-bound ReverseEngineer still serves when no factory is wired (tests).
func TestReverseEngineer_LegacyFallback(t *testing.T) {
	h := &DeployHandlers{d: DeployDeps{ReverseEngineer: fakeRevEng{}}}
	if svc := h.reverseEngineer(httptest.NewRequest(http.MethodPost, "/x", nil)); svc == nil {
		t.Fatal("legacy ReverseEngineer must be returned when no factory is set")
	}
}

// End-to-end through the audit handler: the endpoint must call the factory-built
// service and return 200 with the report.
func TestHandleReverseEngineer_UsesFactoryService(t *testing.T) {
	calls := 0
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID: "BOOT",
		ReverseEngineerFactory: func(string, string) DeployReverseEngineerSvc {
			return fakeRevEng{calls: &calls}
		},
	}}
	body := strings.NewReader(`{"project":"acme-api-qa","region":"us-central1","env":"qa"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.reverse-engineer", body)
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	rec := httptest.NewRecorder()

	h.handleReverseEngineer(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("factory-built service must be called exactly once, got %d", calls)
	}
}

// Same for the reconcile-graph (write-back) handler — review Minor: it shares
// the factory path and must not silently keep using the boot-scoped service.
func TestHandleReconcileGraph_UsesFactoryService(t *testing.T) {
	calls := 0
	h := &DeployHandlers{d: DeployDeps{
		BootWorkspaceID: "BOOT",
		ReverseEngineerFactory: func(string, string) DeployReverseEngineerSvc {
			return fakeRevEng{calls: &calls}
		},
	}}
	body := strings.NewReader(`{"project":"acme-api-qa","region":"us-central1","env":"qa"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.reconcile-graph", body)
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	rec := httptest.NewRecorder()

	h.handleReconcileGraph(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("factory-built service must be called exactly once, got %d", calls)
	}
}

// The EP-117 read filter: a repo decorated for requestor COMP within scope ORCH
// must hide manifests COMP cannot read (owned by a sibling, no consumer grant)
// and reject writes outright.
func TestAuthzManifestReadRepo_FiltersReads(t *testing.T) {
	mine := deploy.Manifest{Service: "svc-a", Env: deploy.Env("qa"),
		Ownership: shared.Ownership{OwnerWorkspaceID: "COMP"}}
	sibling := deploy.Manifest{Service: "svc-b", Env: deploy.Env("qa"),
		Ownership: shared.Ownership{OwnerWorkspaceID: "OTHER-COMP"}}
	repo := NewAuthzManifestReadRepo(stubManifestRepo{items: []deploy.Manifest{mine, sibling}}, "COMP", "ORCH")

	list, err := repo.ListManifests(context.Background(), deploy.Env("qa"))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Service != "svc-a" {
		t.Fatalf("read filter must return only COMP-readable manifests, got %+v", list)
	}
	if _, err := repo.GetManifest(context.Background(), "svc-b", deploy.Env("qa")); err == nil {
		t.Fatal("get of a sibling-owned manifest must not succeed")
	}
	if err := repo.SaveManifest(context.Background(), mine); err == nil {
		t.Fatal("writes through the read-only decorator must fail")
	}
}

type stubManifestRepo struct{ items []deploy.Manifest }

func (s stubManifestRepo) GetManifest(_ context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	for _, m := range s.items {
		if m.Service == service && m.Env == env {
			return m, nil
		}
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}

func (s stubManifestRepo) SaveManifest(context.Context, deploy.Manifest) error { return nil }

func (s stubManifestRepo) ListManifests(context.Context, deploy.Env) ([]deploy.Manifest, error) {
	return s.items, nil
}

func (s stubManifestRepo) DeleteManifest(context.Context, string, deploy.Env) error { return nil }
