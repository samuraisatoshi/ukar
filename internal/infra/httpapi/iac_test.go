package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Fake service implementations (all names prefixed fakeIaC to avoid collisions
// with the deploy teammate's fakes in deploy_test.go).
// ---------------------------------------------------------------------------

type fakeIaCConfigSvc struct {
	parityResults []iac.ParityResult
	matrix        iac.ConfigMatrix
	problems      []string
	err           error
}

func (f *fakeIaCConfigSvc) Upsert(_ context.Context, _ string, _ iac.ConfigEnv, _ string, _ bool, _, _, _ string) error {
	return f.err
}
func (f *fakeIaCConfigSvc) Matrix(_ context.Context, _ []iac.ConfigEnv) (iac.ConfigMatrix, error) {
	return f.matrix, f.err
}
func (f *fakeIaCConfigSvc) ParityCheck(_ context.Context, _ []iac.ConfigEnv) ([]iac.ParityResult, error) {
	return f.parityResults, f.err
}
func (f *fakeIaCConfigSvc) Promote(_ context.Context, _ string, _, _ iac.ConfigEnv) error {
	return f.err
}
func (f *fakeIaCConfigSvc) Preflight(_ context.Context, _ iac.ConfigEnv) ([]string, error) {
	return f.problems, f.err
}
func (f *fakeIaCConfigSvc) List(_ context.Context, _ iac.ConfigEnv) ([]iac.ConfigKey, error) {
	return nil, f.err
}

// Re-implement Promote with correct typed signature to satisfy IaCConfigSvc.
// (The one above used string types — redefine for interface compliance.)

type fakeIaCDomainSvc struct {
	domains []iac.IaCDomain
	domain  iac.IaCDomain
	plan    iac.Plan
	order   []string
	err     error
}

func (f *fakeIaCDomainSvc) Init(_ context.Context, name string, _ []string, _ []iac.Resource, _, _, _ string) (iac.IaCDomain, error) {
	return iac.IaCDomain{Name: name, Status: iac.DomainStatusPlanned}, f.err
}
func (f *fakeIaCDomainSvc) List(_ context.Context) ([]iac.IaCDomain, error) {
	return f.domains, f.err
}
func (f *fakeIaCDomainSvc) Get(_ context.Context, _ string) (iac.IaCDomain, error) {
	return f.domain, f.err
}
func (f *fakeIaCDomainSvc) Plan(_ context.Context, _ string, _ iac.IaCDomain) (iac.Plan, error) {
	return f.plan, f.err
}
func (f *fakeIaCDomainSvc) DependencyOrder(_ context.Context) ([]string, error) {
	return f.order, f.err
}

type fakeIaCDriftSvc struct {
	report iac.DriftReport
	err    error
}

func (f *fakeIaCDriftSvc) Detect(_ context.Context, _ string) (iac.DriftReport, error) {
	return f.report, f.err
}
func (f *fakeIaCDriftSvc) Latest(_ context.Context, _ string) (iac.DriftReport, error) {
	return f.report, f.err
}

type fakeIaCApplySvc struct{ err error }

func (f fakeIaCApplySvc) Apply(_ context.Context, _ string) error       { return f.err }
func (f fakeIaCApplySvc) MarkDrifted(_ context.Context, _ string) error { return f.err }
func (f fakeIaCApplySvc) Fail(_ context.Context, _ string) error        { return f.err }

type fakeIaCVizSvc struct{ diagram string }

func (f fakeIaCVizSvc) Topology(_ []iac.IaCDomain) string                                  { return f.diagram }
func (f fakeIaCVizSvc) ConfigGraph(_ iac.ConfigMatrix, _ []iac.ConfigEnv) string           { return f.diagram }
func (f fakeIaCVizSvc) ParityMatrix(_ []iac.ParityResult, _ []iac.ConfigEnv) string        { return f.diagram }
func (f fakeIaCVizSvc) DriftDashboard(_ iac.DriftReport) string                            { return f.diagram }

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func iacPost(h *httpapi.IaCHandlers, path string, body any) *httptest.ResponseRecorder {
	return iacPostWS(h, path, body, "")
}

// iacPostWS is like iacPost but injects X-Ukar-Workspace when ws is non-empty.
func iacPostWS(h *httpapi.IaCHandlers, path string, body any, ws string) *httptest.ResponseRecorder {
	buf, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	if ws != "" {
		req.Header.Set("X-Ukar-Workspace", ws)
	}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(w, req)
	return w
}

// newIaCHandlers builds IaCHandlers with constant factory fakes (workspace
// parameter is accepted but ignored — each factory always returns the same fake).
// Tests that need workspace-aware routing use newIaCHandlersWS instead.
func newIaCHandlers(
	cfg *fakeIaCConfigSvc,
	dom *fakeIaCDomainSvc,
	drift *fakeIaCDriftSvc,
	apply fakeIaCApplySvc,
	viz fakeIaCVizSvc,
) *httpapi.IaCHandlers {
	return httpapi.NewIaCHandlers(httpapi.IaCDeps{
		ConfigFactory: func(_ string) httpapi.IaCConfigSvc { return cfg },
		DomainFactory: func(_ string) httpapi.IaCDomainSvc { return dom },
		DriftFactory:  func(_ string) httpapi.IaCDriftSvc { return drift },
		ApplyFactory:  func(_ string) httpapi.IaCApplySvc { return apply },
		Viz:           viz,
		BootWorkspaceID: "WS-BOOT",
	})
}

// newIaCHandlersWS builds IaCHandlers with workspace-keyed fake factories for
// isolation tests (CD-709 post-condition 6).
func newIaCHandlersWS(
	cfgByWS map[string]*fakeIaCConfigSvc,
	domByWS map[string]*fakeIaCDomainSvc,
	driftByWS map[string]*fakeIaCDriftSvc,
	applyByWS map[string]fakeIaCApplySvc,
	viz fakeIaCVizSvc,
	boot string,
) *httpapi.IaCHandlers {
	return httpapi.NewIaCHandlers(httpapi.IaCDeps{
		ConfigFactory: func(ws string) httpapi.IaCConfigSvc { return cfgByWS[ws] },
		DomainFactory: func(ws string) httpapi.IaCDomainSvc { return domByWS[ws] },
		DriftFactory:  func(ws string) httpapi.IaCDriftSvc { return driftByWS[ws] },
		ApplyFactory:  func(ws string) httpapi.IaCApplySvc { return applyByWS[ws] },
		Viz:           viz,
		BootWorkspaceID: boot,
	})
}

// ---------------------------------------------------------------------------
// config-parity
// ---------------------------------------------------------------------------

func TestIaCConfigParityHappy(t *testing.T) {
	cfg := &fakeIaCConfigSvc{
		parityResults: []iac.ParityResult{
			{Name: "DB_URL", Missing: []iac.ConfigEnv{iac.ConfigEnvStaging}},
		},
	}
	h := newIaCHandlers(cfg, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.config-parity", map[string]any{"envs": []string{"dev", "staging"}})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "DB_URL") {
		t.Errorf("expected 'DB_URL' in body: %s", w.Body.String())
	}
}

func TestIaCConfigParityNotFoundError(t *testing.T) {
	cfg := &fakeIaCConfigSvc{err: iac.ErrNotFound}
	h := newIaCHandlers(cfg, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.config-parity", map[string]any{"envs": []string{"dev"}})

	if w.Code != http.StatusNotFound {
		t.Errorf("ErrNotFound must map to 404, got %d", w.Code)
	}
}

func TestIaCConfigParityValidationError(t *testing.T) {
	cfg := &fakeIaCConfigSvc{err: iac.ErrInvalidEnv}
	h := newIaCHandlers(cfg, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.config-parity", map[string]any{"envs": []string{"bad"}})

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("ErrInvalidEnv must map to 422, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// domain-plan
// ---------------------------------------------------------------------------

func TestIaCDomainPlanHappy(t *testing.T) {
	plan := iac.Plan{
		Domain: "infra",
		Adds:   []iac.Resource{{Name: "db", Kind: "gcp_cloudsql", Attrs: map[string]string{}}},
	}
	dom := &fakeIaCDomainSvc{plan: plan}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, dom, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.domain-plan", map[string]any{
		"name":    "infra",
		"desired": map[string]any{},
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "infra") {
		t.Errorf("expected domain 'infra' in body: %s", w.Body.String())
	}
}

func TestIaCDomainPlanNotFound(t *testing.T) {
	dom := &fakeIaCDomainSvc{err: iac.ErrNotFound}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, dom, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.domain-plan", map[string]any{"name": "ghost"})

	if w.Code != http.StatusNotFound {
		t.Errorf("want 404, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// drift-detect
// ---------------------------------------------------------------------------

func TestIaCDriftDetectHappy(t *testing.T) {
	report := iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "db", Kind: iac.DriftKindChanged, Field: "region", Want: "a", Got: "b"},
		},
	}
	drift := &fakeIaCDriftSvc{report: report}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, drift, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.drift-detect", map[string]any{"name": "infra"})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "db") {
		t.Errorf("expected resource 'db' in body: %s", w.Body.String())
	}
}

func TestIaCDriftDetectInspectorUnavailable(t *testing.T) {
	drift := &fakeIaCDriftSvc{err: iac.ErrInspectorUnavailable}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, drift, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.drift-detect", map[string]any{"name": "infra"})

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("ErrInspectorUnavailable must map to 422, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// apply
// ---------------------------------------------------------------------------

func TestIaCApplyHappy(t *testing.T) {
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.apply", map[string]any{"name": "infra"})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"ack":true`) {
		t.Errorf("expected ack:true in body: %s", w.Body.String())
	}

}

func TestIaCApplyInvalidTransition(t *testing.T) {
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{},
		fakeIaCApplySvc{err: iac.ErrInvalidTransition}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.apply", map[string]any{"name": "infra"})

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("ErrInvalidTransition must map to 422, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// viz-topology — assert body contains Mermaid header
// ---------------------------------------------------------------------------

func TestIaCVizTopologyMermaidHeader(t *testing.T) {
	diagram := "graph TD\n    infra[\"infra\\napplied\"]\n"
	viz := fakeIaCVizSvc{diagram: diagram}
	dom := &fakeIaCDomainSvc{
		domains: []iac.IaCDomain{{Name: "infra", Status: iac.DomainStatusApplied}},
	}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, dom, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, viz)
	w := iacPost(h, "/tools/iac.viz-topology", map[string]any{})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "graph ") {
		t.Errorf("body must contain Mermaid header 'graph ': %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "mermaid") {
		t.Errorf("body must contain 'mermaid' key: %s", w.Body.String())
	}
}

// TestIaCConfigMatrixMasksSecretValue is the B1 regression guard: the
// config-matrix read boundary must never serialise a secret key's plaintext
// value. The fake repo deliberately holds a secret with a non-empty value
// (stale/illegal state Preflight is meant to flag); the HTTP layer must mask it.
func TestIaCConfigMatrixMasksSecretValue(t *testing.T) {
	const rawSecret = "super-secret-db-password-must-not-leak-1234"
	cfg := &fakeIaCConfigSvc{
		matrix: iac.ConfigMatrix{
			"DB_PASSWORD": {
				iac.ConfigEnvDev: {
					Name:   "DB_PASSWORD",
					Env:    iac.ConfigEnvDev,
					Value:  rawSecret,
					Secret: true,
				},
			},
			"REGION": {
				iac.ConfigEnvDev: {
					Name:  "REGION",
					Env:   iac.ConfigEnvDev,
					Value: "us-central1",
				},
			},
		},
	}
	h := newIaCHandlers(cfg, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{}, fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.config-matrix", map[string]any{"envs": []string{"dev"}})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, rawSecret) {
		t.Fatalf("SECURITY: secret plaintext leaked in config-matrix response: %s", body)
	}
	if !strings.Contains(body, shared.MaskedValue) {
		t.Errorf("expected masked value %q in body: %s", shared.MaskedValue, body)
	}
	// Non-secret values must still be returned verbatim.
	if !strings.Contains(body, "us-central1") {
		t.Errorf("non-secret value should be present: %s", body)
	}
}

// ---------------------------------------------------------------------------
// CD-709: workspace isolation — X-Ukar-Workspace routes to correct factory
// ---------------------------------------------------------------------------

// TestIaCWorkspaceIsolationConfigUpsert verifies that a request with header
// X-Ukar-Workspace: WS-B routes to WS-B's ConfigSvc factory, not the boot WS-A.
func TestIaCWorkspaceIsolationConfigUpsert(t *testing.T) {
	cfgA := &fakeIaCConfigSvc{}
	cfgB := &fakeIaCConfigSvc{}

	cfgByWS := map[string]*fakeIaCConfigSvc{"WS-A": cfgA, "WS-B": cfgB}
	domByWS := map[string]*fakeIaCDomainSvc{"WS-A": {}, "WS-B": {}}
	driftByWS := map[string]*fakeIaCDriftSvc{"WS-A": {}, "WS-B": {}}
	applyByWS := map[string]fakeIaCApplySvc{"WS-A": {}, "WS-B": {}}

	h := newIaCHandlersWS(cfgByWS, domByWS, driftByWS, applyByWS, fakeIaCVizSvc{}, "WS-A")

	// Request routed to WS-B via header.
	w := iacPostWS(h, "/tools/iac.config-upsert", map[string]any{
		"name": "DB_URL", "env": "dev", "value": "postgres://b", "secret": false,
	}, "WS-B")

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	// cfgA must NOT have been called (it would have returned 200 anyway, but
	// the real guard is that driftSvc for WS-B is a different instance).
	// We verify routing indirectly: inject an error only on WS-A's factory so
	// that a mis-routed request would return 500.
	cfgA.err = iac.ErrNotFound
	w2 := iacPostWS(h, "/tools/iac.config-upsert", map[string]any{
		"name": "DB_URL", "env": "dev", "value": "postgres://b", "secret": false,
	}, "WS-B")
	if w2.Code != http.StatusOK {
		t.Errorf("WS-B request must not be affected by WS-A error; got %d: %s", w2.Code, w2.Body.String())
	}
}

// TestIaCWorkspaceIsolationDriftDetect verifies that drift-detect with
// X-Ukar-Workspace: WS-B uses WS-B's DriftSvc (distinct report) and a request
// without the header falls back to the boot workspace (WS-A).
func TestIaCWorkspaceIsolationDriftDetect(t *testing.T) {
	reportA := iac.DriftReport{Drifts: []iac.Drift{{Domain: "ws-a-domain", Resource: "r1", Kind: iac.DriftKindChanged, Field: "f", Want: "x", Got: "y"}}}
	reportB := iac.DriftReport{Drifts: []iac.Drift{{Domain: "ws-b-domain", Resource: "r2", Kind: iac.DriftKindChanged, Field: "f", Want: "x", Got: "y"}}}

	cfgByWS := map[string]*fakeIaCConfigSvc{"WS-A": {}, "WS-B": {}}
	domByWS := map[string]*fakeIaCDomainSvc{"WS-A": {}, "WS-B": {}}
	driftByWS := map[string]*fakeIaCDriftSvc{
		"WS-A": {report: reportA},
		"WS-B": {report: reportB},
	}
	applyByWS := map[string]fakeIaCApplySvc{"WS-A": {}, "WS-B": {}}

	h := newIaCHandlersWS(cfgByWS, domByWS, driftByWS, applyByWS, fakeIaCVizSvc{}, "WS-A")

	// Request to WS-B must return WS-B's report.
	wB := iacPostWS(h, "/tools/iac.drift-detect", map[string]any{"name": "infra"}, "WS-B")
	if wB.Code != http.StatusOK {
		t.Fatalf("WS-B want 200, got %d: %s", wB.Code, wB.Body.String())
	}
	if !strings.Contains(wB.Body.String(), "ws-b-domain") {
		t.Errorf("WS-B response must contain ws-b-domain, got: %s", wB.Body.String())
	}
	if strings.Contains(wB.Body.String(), "ws-a-domain") {
		t.Errorf("WS-B response must NOT contain ws-a-domain (boot leak), got: %s", wB.Body.String())
	}

	// Request without header falls back to boot (WS-A).
	wA := iacPost(h, "/tools/iac.drift-detect", map[string]any{"name": "infra"})
	if wA.Code != http.StatusOK {
		t.Fatalf("WS-A (boot) want 200, got %d: %s", wA.Code, wA.Body.String())
	}
	if !strings.Contains(wA.Body.String(), "ws-a-domain") {
		t.Errorf("boot-workspace response must contain ws-a-domain, got: %s", wA.Body.String())
	}
}
