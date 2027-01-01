package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── configurable fakes ────────────────────────────────────────────────────────

type cardReaderWithScopeDoc struct {
	scopeDoc string
}

func (c cardReaderWithScopeDoc) GetCard(_ context.Context, id string) (kanban.Card, error) {
	return kanban.Card{ID: id, Title: "test card", ScopeDoc: c.scopeDoc}, nil
}
func (c cardReaderWithScopeDoc) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

type govSvcWithGates struct {
	fakeGovSvc
	gates []kanban.Gate
}

func (g govSvcWithGates) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return g.gates, nil
}

// passedGate builds a Gate with GatePassed status for tests.
func passedGate(name string) kanban.Gate {
	now := time.Now()
	return kanban.Gate{
		CardID:     "CD-T",
		Phase:      "ready",
		Name:       name,
		Status:     kanban.GatePassed,
		Required:   true,
		ResolvedAt: now,
	}
}

// pendingGate builds a blocking Gate with GatePending status for tests.
func pendingGate(phase, name string) kanban.Gate {
	return kanban.Gate{
		CardID:   "CD-T",
		Phase:    phase,
		Name:     name,
		Status:   kanban.GatePending,
		Required: true,
	}
}

func newSddTlaServer(cards kanban.CardReader, gov httpapi.GovSvc) *httptest.Server {
	h := httpapi.NewKanbanHandlers(httpapi.KanbanDeps{
		Card:    fakeCardSvc{},
		Sprint:  fakeSprintSvc{},
		Epic:    fakeEpicSvc{},
		Gov:     gov,
		Board:   fakeBoardSvc{},
		Cards:   cards,
		Sprints: fakeSprintRepo{},
		Epics:   fakeEpicRepo{},
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// ── gate-pass sdd-tla validation ──────────────────────────────────────────────

// TestSddTlaGatePass_BlockedNoScopeDoc: card lacks scope_doc → 422
func TestSddTlaGatePass_BlockedNoScopeDoc(t *testing.T) {
	t.Parallel()
	srv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: ""},
		govSvcWithGates{fakeGovSvc: fakeGovSvc{}, gates: []kanban.Gate{passedGate("tla-check")}},
	)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"ready","name":"sdd-tla","evidence":"spec verified"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", resp.StatusCode)
	}
}

// TestSddTlaGatePass_BlockedNoTlaCheck: scope_doc set but no tla-check gate → 422
func TestSddTlaGatePass_BlockedNoTlaCheck(t *testing.T) {
	t.Parallel()
	srv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: "obsidian-vault/cards/CD-T.md"},
		govSvcWithGates{fakeGovSvc: fakeGovSvc{}, gates: []kanban.Gate{}},
	)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"ready","name":"sdd-tla","evidence":"spec verified"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", resp.StatusCode)
	}
}

// TestSddTlaGatePass_AllowedWhenTlaCheckPassed: both conditions met → 200
func TestSddTlaGatePass_AllowedWhenTlaCheckPassed(t *testing.T) {
	t.Parallel()
	srv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: "obsidian-vault/cards/CD-T.md"},
		govSvcWithGates{
			fakeGovSvc: fakeGovSvc{},
			gates:      []kanban.Gate{passedGate("tla-check")},
		},
	)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"ready","name":"sdd-tla","evidence":"tla-check output: model valid"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("want 200, got %d", resp.StatusCode)
	}
}

// TestSddTlaGatePass_GroomingPhaseEnforced: grooming phase enforces tla-check too.
func TestSddTlaGatePass_GroomingPhaseEnforced(t *testing.T) {
	t.Parallel()
	blockedSrv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: "obsidian-vault/cards/CD-T.md"},
		govSvcWithGates{fakeGovSvc: fakeGovSvc{}, gates: []kanban.Gate{}},
	)
	defer blockedSrv.Close()
	resp := post(t, blockedSrv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"grooming","name":"sdd-tla","evidence":"spec verified"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("grooming without tla-check: want 422, got %d", resp.StatusCode)
	}

	okSrv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: "obsidian-vault/cards/CD-T.md"},
		govSvcWithGates{fakeGovSvc: fakeGovSvc{}, gates: []kanban.Gate{passedGate("tla-check")}},
	)
	defer okSrv.Close()
	resp2 := post(t, okSrv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"grooming","name":"sdd-tla","evidence":"tla-check output: model valid"}`)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Errorf("grooming with tla-check: want 200, got %d", resp2.StatusCode)
	}
}

// TestSddTlaGatePass_OtherGatesUnaffected: non-sdd-tla gates bypass validation → 200
func TestSddTlaGatePass_OtherGatesUnaffected(t *testing.T) {
	t.Parallel()
	srv := newSddTlaServer(
		cardReaderWithScopeDoc{scopeDoc: ""},
		govSvcWithGates{fakeGovSvc: fakeGovSvc{}, gates: []kanban.Gate{}},
	)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.gate-pass",
		`{"card_id":"CD-T","phase":"doing","name":"build","evidence":"ci passed"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("want 200, got %d", resp.StatusCode)
	}
}

// ── auto-groom sdd-tla gate guard ─────────────────────────────────────────────

// alwaysErrInference deterministically simulates "no inference configured"
// (equivalent to the unexported noopCompleter in kbhttp), independent of
// whatever OLLAMA_URL/claude binary happen to be on the host running the
// tests. claudecli.Available() does exec.LookPath("claude"), which finds the
// Claude Code binary itself on any machine running Claude Code — including
// the session driving these very tests — so relying on real auto-detection
// landing on "not configured" is not deterministic (CD-KANBANINTEL-COMPLETER-TEST-SEAM).
type alwaysErrInference struct{}

func (alwaysErrInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return "", errors.New("local inference not configured: set OLLAMA_URL or claude-cli")
}

func newAutoGroomServer(gateRepo kanban.GateRepo) *httptest.Server {
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlers(httpapi.KanbanIntelDeps{
		WorkspaceID: "default",
		Gates:       gateRepo,
		Completer:   alwaysErrInference{},
		CardsFactory: func(_ string) kanban.CardReader {
			return &stubCardReader21{}
		},
		MetaFactory: func(_ string) kanban.CardMetadataWriter {
			return &stubCardMeta21{}
		},
	}).Register(mux)
	return httptest.NewServer(mux)
}

// TestAutoGroom_BlockedBySddTlaGate: blocking sdd-tla gate present → 422
func TestAutoGroom_BlockedBySddTlaGate(t *testing.T) {
	t.Parallel()
	gateRepo := &stubGateRepo21BlockingSddTla{}
	srv := newAutoGroomServer(gateRepo)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.auto-groom",
		`{"card_id":"CD-T","title":"Some feature"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d", resp.StatusCode)
	}
}

// TestAutoGroom_PassesWhenNoSddTlaGate: no blocking gate → gate check passes,
// then inference missing (injected alwaysErrInference) → 503. Gate path is
// not the failure.
func TestAutoGroom_PassesWhenNoSddTlaGate(t *testing.T) {
	t.Parallel()
	srv := newAutoGroomServer(&stubGateRepo21{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.auto-groom",
		`{"card_id":"CD-T","title":"Some feature"}`)
	defer resp.Body.Close()
	// Gate check passes; injected alwaysErrInference → 503.
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503, got %d", resp.StatusCode)
	}
}

// TestAutoGroom_NoCardIDSkipsGateCheck: card_id absent → gate check skipped,
// then inference missing (injected alwaysErrInference) → 503.
func TestAutoGroom_NoCardIDSkipsGateCheck(t *testing.T) {
	t.Parallel()
	gateRepo := &stubGateRepo21BlockingSddTla{}
	srv := newAutoGroomServer(gateRepo)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.auto-groom", `{"title":"Some feature"}`)
	defer resp.Body.Close()
	// card_id absent → gate check skipped; injected alwaysErrInference → 503.
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503, got %d", resp.StatusCode)
	}
}

// ── KanbanIntel fail-closed tests (CD-705-T01) ───────────────────────────────

// stubGateRepoErrOnList always returns an error from ListGatesByPhase (simulates
// a DB/repo failure to test fail-closed behaviour in handleAutoGroom).
type stubGateRepoErrOnList struct{}

func (s *stubGateRepoErrOnList) SaveGate(_ context.Context, _ kanban.Gate) error { return nil }
func (s *stubGateRepoErrOnList) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return nil, errors.New("db unavailable")
}
func (s *stubGateRepoErrOnList) ListGatesByPhase(_ context.Context, _, _ string) ([]kanban.Gate, error) {
	return nil, errors.New("db unavailable")
}

// TestKanbanIntelAutoGroom_NoInference_Returns503: injected alwaysErrInference
// → auto-groom must return 503, not 200.
func TestKanbanIntelAutoGroom_NoInference_Returns503(t *testing.T) {
	t.Parallel()
	// newAutoGroomServer wires KanbanIntelDeps.Completer = alwaysErrInference,
	// deterministically bypassing the OLLAMA_URL/claude-cli auto-detection
	// (which would otherwise find the Claude Code binary itself on PATH).
	srv := newAutoGroomServer(&stubGateRepo21{})
	defer srv.Close()

	// No card_id so gate check is skipped; completer error surfaces immediately.
	resp := post(t, srv.URL+"/tools/kanban.auto-groom", `{"title":"Test card"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503 (inference not configured), got %d", resp.StatusCode)
	}
}

// TestKanbanIntelFastTrack_NoInference_Returns503: injected alwaysErrInference
// → fast-track must return 503.
func TestKanbanIntelFastTrack_NoInference_Returns503(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlers(httpapi.KanbanIntelDeps{
		WorkspaceID: "default",
		Gates:       &stubGateRepo21{},
		Completer:   alwaysErrInference{},
		CardsFactory: func(_ string) kanban.CardReader {
			return &stubCardReader21{}
		},
		MetaFactory: func(_ string) kanban.CardMetadataWriter {
			return &stubCardMeta21{}
		},
	}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.fast-track", `{"title":"New card","epic_id":"EP-1"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("want 503 (inference not configured), got %d", resp.StatusCode)
	}
}

// TestKanbanIntelAutoGroom_GateListError_Returns500: when ListGatesByPhase fails
// the handler must respond 500 (fail-closed) instead of skipping the gate check.
func TestKanbanIntelAutoGroom_GateListError_Returns500(t *testing.T) {
	t.Parallel()
	srv := newAutoGroomServer(&stubGateRepoErrOnList{})
	defer srv.Close()

	// card_id present so the gate check runs and hits the error path.
	resp := post(t, srv.URL+"/tools/kanban.auto-groom",
		`{"card_id":"CD-T","title":"Some feature"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("want 500 (gate check fail-closed), got %d", resp.StatusCode)
	}
}

// stubGateRepo21BlockingSddTla returns a blocking sdd-tla gate in the ready phase.
type stubGateRepo21BlockingSddTla struct{}

func (s *stubGateRepo21BlockingSddTla) SaveGate(_ context.Context, _ kanban.Gate) error {
	return nil
}
func (s *stubGateRepo21BlockingSddTla) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return []kanban.Gate{pendingGate("ready", "sdd-tla")}, nil
}
func (s *stubGateRepo21BlockingSddTla) ListGatesByPhase(_ context.Context, _, _ string) ([]kanban.Gate, error) {
	return []kanban.Gate{pendingGate("ready", "sdd-tla")}, nil
}
