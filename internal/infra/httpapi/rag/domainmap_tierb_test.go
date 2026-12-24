package raghttp

// domainmap_tierb_test.go — unit tests for the 16 Tier-B handlers.
// Same internal package as domainmap_test.go so unexported interfaces are visible.
// Fakes prefixed "tb" to avoid collision with Tier-A fakes.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// Tier-B fakes
// ---------------------------------------------------------------------------

type tbFakeImplQuerier struct {
	entities []domainmap.CodeEntity
	err      error
}

func (f *tbFakeImplQuerier) Implementors(_ *http.Request, _, _ string) ([]domainmap.CodeEntity, error) {
	return f.entities, f.err
}

type tbFakeCrossImpacter struct {
	impacted []string
	err      error
}

func (f *tbFakeCrossImpacter) CrossImpact(_ *http.Request, _, _, _ string, _ []domainmap.RelationKind, _ int) ([]string, error) {
	return f.impacted, f.err
}

type tbFakeDependents struct {
	dependents []string
	err        error
}

func (f *tbFakeDependents) Dependents(_ *http.Request, _, _ string, _ []domainmap.RelationKind, _ int) ([]string, error) {
	return f.dependents, f.err
}

type tbFakeConformance struct {
	results []domainmap.ConformanceResult
	passed  bool
	err     error
}

func (f *tbFakeConformance) Check(_ *http.Request, _ string) ([]domainmap.ConformanceResult, error) {
	return f.results, f.err
}
func (f *tbFakeConformance) Gate(_ *http.Request, _ string) (bool, []domainmap.ConformanceResult, error) {
	return f.passed, f.results, f.err
}

type tbFakeReporter struct {
	snap     domainmap.Snapshot
	diff     dmapp.BaselineDiff
	brief    dmapp.Brief
	entities []domainmap.CodeEntity
	err      error
}

func (f *tbFakeReporter) SnapshotReport(_ *http.Request, _ string) (domainmap.Snapshot, error) {
	return f.snap, f.err
}
func (f *tbFakeReporter) BaselineReport(_ *http.Request, _, _ string) (dmapp.BaselineDiff, error) {
	return f.diff, f.err
}
func (f *tbFakeReporter) CardContext(_ *http.Request, _ string, _ []string) ([]domainmap.CodeEntity, error) {
	return f.entities, f.err
}
func (f *tbFakeReporter) ContextBrief(_ *http.Request, _ string) (dmapp.Brief, error) {
	return f.brief, f.err
}
func (f *tbFakeReporter) Federate(_ *http.Request, _ string, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return domainmap.ExtractResult{}, domainmap.ErrFederateNotSupported
}

type tbFakeResetter struct {
	err    error
	report domainmap.VectorPurgeReport
	called bool
}

func (f *tbFakeResetter) Reset(_ *http.Request, ws string) (domainmap.VectorPurgeReport, error) {
	f.called = true
	r := f.report
	r.WorkspaceID = ws
	return r, f.err
}

type tbFakeContractRepo struct {
	contracts []domainmap.Contract
	saveErr   error
}

func (f *tbFakeContractRepo) Save(_ context.Context, c domainmap.Contract) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.contracts = append(f.contracts, c)
	return nil
}
func (f *tbFakeContractRepo) Get(_ context.Context, _, _ string) (domainmap.Contract, error) {
	if len(f.contracts) == 0 {
		return domainmap.Contract{}, domainmap.ErrNotFound
	}
	return f.contracts[0], nil
}
func (f *tbFakeContractRepo) List(_ context.Context, _ string) ([]domainmap.Contract, error) {
	return f.contracts, nil
}
func (f *tbFakeContractRepo) Delete(_ context.Context, _, _ string) error { return nil }

type tbFakeViewRepo struct {
	views []domainmap.DomainView
	err   error
}

func (f *tbFakeViewRepo) Get(_ context.Context, name, _ string) (domainmap.DomainView, error) {
	for _, v := range f.views {
		if v.Name == name {
			return v, nil
		}
	}
	if f.err != nil {
		return domainmap.DomainView{}, f.err
	}
	return domainmap.DomainView{}, domainmap.ErrNotFound
}
func (f *tbFakeViewRepo) List(_ context.Context, _ string) ([]domainmap.DomainView, error) {
	return f.views, f.err
}
func (f *tbFakeViewRepo) Save(_ context.Context, v domainmap.DomainView) error {
	f.views = append(f.views, v)
	return nil
}
func (f *tbFakeViewRepo) Delete(_ context.Context, _, _ string) error { return nil }

// ---------------------------------------------------------------------------
// Builder helper
// ---------------------------------------------------------------------------

func buildTierB(
	iq tbImplementorQuerier,
	ci tbCrossImpacter,
	co tbConformance,
	rp tbReporter,
	rs tbResetter,
	az domainmapAnalyzer,
	cr domainmap.ContractRepo,
	vr domainmap.ViewRepo,
) *DomainMapTierBHandlers {
	return NewTestTierBHandlers(iq, ci, &tbFakeDependents{}, co, rp, rs, az, cr, vr, nil, "", nil)
}

// buildTierBWithBase is buildTierB with a real analyzeBase, for tests that
// exercise handleEntityEnrich's confineRoot check (needs a directory that
// actually exists on disk — see rootguard.go's canonicalDir).
func buildTierBWithBase(
	iq tbImplementorQuerier,
	ci tbCrossImpacter,
	co tbConformance,
	rp tbReporter,
	rs tbResetter,
	az domainmapAnalyzer,
	cr domainmap.ContractRepo,
	vr domainmap.ViewRepo,
	analyzeBase string,
) *DomainMapTierBHandlers {
	return NewTestTierBHandlers(iq, ci, &tbFakeDependents{}, co, rp, rs, az, cr, vr, nil, analyzeBase, nil)
}

// buildTierBDependents is buildTierB with an explicit tbDependents fake, for
// tests exercising handleDependents (the reverse-impact handler).
func buildTierBDependents(dp tbDependents) *DomainMapTierBHandlers {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	return NewTestTierBHandlers(iq, ci, dp, co, rp, rs, az, cr, vr, nil, "", nil)
}

func tbDefaults() (tbImplementorQuerier, tbCrossImpacter, tbConformance, tbReporter, tbResetter, domainmapAnalyzer, domainmap.ContractRepo, domainmap.ViewRepo) {
	return &tbFakeImplQuerier{}, &tbFakeCrossImpacter{}, &tbFakeConformance{}, &tbFakeReporter{}, &tbFakeResetter{}, &fakeAnalyzer{}, &tbFakeContractRepo{}, &tbFakeViewRepo{}
}

func serveTierB(t *testing.T, h *DomainMapTierBHandlers, route string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, route, bytes.NewReader(b))
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(w, req)
	return w
}

// ---------------------------------------------------------------------------
// 1. implementors
// ---------------------------------------------------------------------------

func TestTierB_Implementors_HappyPath(t *testing.T) {
	e, _ := domainmap.NewCodeEntity("pkg.Impl", domainmap.EntityKindStruct, "Impl", "pkg", "f.go", 1, "ws", "", nil)
	_, ci, co, rp, rs, az, cr, vr := tbDefaults()
	iq := &tbFakeImplQuerier{entities: []domainmap.CodeEntity{e}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.implementors",
		map[string]string{"workspace_id": "ws", "interface_fqn": "pkg.Iface"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
}

func TestTierB_Implementors_ErrTypeCheckRequired(t *testing.T) {
	_, ci, co, rp, rs, az, cr, vr := tbDefaults()
	iq := &tbFakeImplQuerier{err: domainmap.ErrTypeCheckRequired}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.implementors",
		map[string]string{"workspace_id": "ws", "interface_fqn": "pkg.Iface"})
	if w.Code != http.StatusConflict {
		t.Errorf("status: got %d, want 409", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 2. cross-impact
// ---------------------------------------------------------------------------

func TestTierB_CrossImpact_HappyPath(t *testing.T) {
	iq, _, co, rp, rs, az, cr, vr := tbDefaults()
	ci := &tbFakeCrossImpacter{impacted: []string{"pkg.C"}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.cross-impact",
		map[string]any{"workspace_id": "ws", "fqn_a": "pkg.A", "fqn_b": "pkg.B"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 3. conformance-check
// ---------------------------------------------------------------------------

func TestTierB_ConformanceCheck_HappyPath(t *testing.T) {
	iq, ci, _, rp, rs, az, cr, vr := tbDefaults()
	co := &tbFakeConformance{results: []domainmap.ConformanceResult{{Rule: "r1", Passed: true}}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.conformance-check",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 4. gate-check
// ---------------------------------------------------------------------------

func TestTierB_GateCheck_HappyPath(t *testing.T) {
	iq, ci, _, rp, rs, az, cr, vr := tbDefaults()
	co := &tbFakeConformance{passed: true}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.gate-check",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var body map[string]any
	json.NewDecoder(w.Body).Decode(&body)
	if _, ok := body["passed"]; !ok {
		t.Error("response missing 'passed' key")
	}
}

// ---------------------------------------------------------------------------
// 5. snapshot
// ---------------------------------------------------------------------------

func TestTierB_Snapshot_HappyPath(t *testing.T) {
	iq, ci, co, _, rs, az, cr, vr := tbDefaults()
	rp := &tbFakeReporter{snap: domainmap.Snapshot{ID: "s1", WorkspaceID: "ws"}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.snapshot",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

func TestTierB_Snapshot_ErrNotFound(t *testing.T) {
	iq, ci, co, _, rs, az, cr, vr := tbDefaults()
	rp := &tbFakeReporter{err: domainmap.ErrNotFound}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.snapshot",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 6. baseline-report
// ---------------------------------------------------------------------------

func TestTierB_BaselineReport_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.baseline-report",
		map[string]string{"workspace_id": "ws", "baseline_id": "b1"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 7. card-context
// ---------------------------------------------------------------------------

func TestTierB_CardContext_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.card-context",
		map[string]any{"workspace_id": "ws", "files": []string{"f.go"}})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 8. context-brief
// ---------------------------------------------------------------------------

func TestTierB_ContextBrief_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.context-brief",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 9. federate → 501
// ---------------------------------------------------------------------------

func TestTierB_Federate_Returns501(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.federate",
		map[string]string{"workspace_id": "ws", "root": "/src"})
	if w.Code != http.StatusNotImplemented {
		t.Errorf("status: got %d, want 501", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 10. contract-register
// ---------------------------------------------------------------------------

func TestTierB_ContractRegister_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, _, vr := tbDefaults()
	cr := &tbFakeContractRepo{}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.contract-register",
		map[string]string{"workspace_id": "ws", "id": "c1", "name": "MyContract", "interface_fqn": "pkg.Iface"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	if len(cr.contracts) != 1 {
		t.Errorf("want 1 saved contract, got %d", len(cr.contracts))
	}
}

// ---------------------------------------------------------------------------
// 11. contract-list
// ---------------------------------------------------------------------------

func TestTierB_ContractList_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, _, vr := tbDefaults()
	cr := &tbFakeContractRepo{contracts: []domainmap.Contract{{ID: "c1", WorkspaceID: "ws"}}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.contract-list",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 12. views
// ---------------------------------------------------------------------------

func TestTierB_Views_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, _ := tbDefaults()
	vr := &tbFakeViewRepo{views: []domainmap.DomainView{{Name: "v1", WorkspaceID: "ws"}}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.views",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 13. view-get
// ---------------------------------------------------------------------------

func TestTierB_ViewGet_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, _ := tbDefaults()
	vr := &tbFakeViewRepo{views: []domainmap.DomainView{{Name: "my-view", WorkspaceID: "ws", Query: "kind:interface"}}}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.view-get",
		map[string]string{"workspace_id": "ws", "name": "my-view"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

func TestTierB_ViewGet_ErrNotFound(t *testing.T) {
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.view-get",
		map[string]string{"workspace_id": "ws", "name": "missing"})
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 14. entity-enrich
// ---------------------------------------------------------------------------

func TestTierB_EntityEnrich_HappyPath(t *testing.T) {
	iq, ci, co, rp, rs, _, cr, vr := tbDefaults()
	az := &fakeAnalyzer{snap: domainmap.Snapshot{ID: "s2"}}
	base := t.TempDir()
	w := serveTierB(t, buildTierBWithBase(iq, ci, co, rp, rs, az, cr, vr, base),
		"/tools/domainmap.entity-enrich",
		map[string]string{"workspace_id": "ws", "root": base})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
}

// ---------------------------------------------------------------------------
// 15. reset
// ---------------------------------------------------------------------------

func TestTierB_Reset_HappyPath(t *testing.T) {
	iq, ci, co, rp, _, az, cr, vr := tbDefaults()
	rs := &tbFakeResetter{}
	w := serveTierB(t, buildTierB(iq, ci, co, rp, rs, az, cr, vr),
		"/tools/domainmap.reset",
		map[string]string{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// 16. dependents
// ---------------------------------------------------------------------------

func TestTierB_Dependents_HappyPath(t *testing.T) {
	dp := &tbFakeDependents{dependents: []string{"pkg.Caller"}}
	w := serveTierB(t, buildTierBDependents(dp),
		"/tools/domainmap.dependents",
		map[string]any{"workspace_id": "ws", "fqn": "pkg.Target"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	var resp dependentsResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Dependents) != 1 || resp.Dependents[0] != "pkg.Caller" {
		t.Errorf("dependents: got %v", resp.Dependents)
	}
}

func TestTierB_Dependents_ErrNotFound(t *testing.T) {
	dp := &tbFakeDependents{err: domainmap.ErrNotFound}
	w := serveTierB(t, buildTierBDependents(dp),
		"/tools/domainmap.dependents",
		map[string]any{"workspace_id": "ws", "fqn": "pkg.Missing"})
	if w.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", w.Code)
	}
}
