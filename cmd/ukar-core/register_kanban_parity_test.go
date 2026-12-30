package main

import (
	"context"
	"net/http/httptest"
	"testing"

	arapp "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

type stubToolIntegrityPort struct {
	calledWS string
	hits     []domainmap.DomainMapSearchResult
}

func (s *stubToolIntegrityPort) QueryByWorkspace(_ context.Context, _ string, ws string, _ int) ([]domainmap.DomainMapSearchResult, error) {
	s.calledWS = ws
	return s.hits, nil
}

type stubCardReader struct{ card kanban.Card }

func (r stubCardReader) GetCard(_ context.Context, _ string) (kanban.Card, error) {
	return r.card, nil
}
func (r stubCardReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{r.card}, nil
}

type stubGateRepo struct{ saved []kanban.Gate }

func (g *stubGateRepo) SaveGate(_ context.Context, gate kanban.Gate) error {
	g.saved = append(g.saved, gate)
	return nil
}
func (g *stubGateRepo) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return g.saved, nil
}
func (g *stubGateRepo) ListGatesByPhase(_ context.Context, _, _ string) ([]kanban.Gate, error) {
	return g.saved, nil
}

func TestBuildCardPortsForWS_WiresParityGatesForSecondaryWorkspace(t *testing.T) {
	deps := coreDeps{
		clock:       systemClock{},
		ragSvc:      &ragapp.Service{},
		ontologySvc: ontoapp.NewService(nil, nil, ontodomain.TBox{}),
	}
	dd := dataDeps{
		analyzeJobs:  dmapp.NewAnalyzeJobManager(nil, systemClock{}),
		ragIndexJobs: dmapp.NewRAGIndexJobManager(nil, nil, systemClock{}),
	}
	ports := buildCardPortsForWS(nil, deps, dd, "secondary-ws", nil, nil, nil, nil, nil, nil, nil)
	if ports.ScopeDocFreshness == nil {
		t.Fatal("expected ScopeDocFreshness wired for secondary workspace")
	}
	if ports.ReviewFreshness == nil {
		t.Fatal("expected ReviewFreshness wired for secondary workspace")
	}
	if ports.OntologyGate == nil {
		t.Fatal("expected OntologyGate wired for secondary workspace")
	}
}

func TestApplyGovernanceParity_WiresToolIntegrityPerWorkspace(t *testing.T) {
	stub := &stubToolIntegrityPort{
		hits: []domainmap.DomainMapSearchResult{{EntityID: "kanban.existing-tool", Score: 0.92}},
	}
	gates := &stubGateRepo{}
	card := kanban.Card{
		ID:          "CD-TOOL-1",
		WorkspaceID: "secondary-ws",
		Title:       "feat(mcp): kanban.duplicate-tool",
		Description: "Create duplicate tool",
		Status:      kanban.StatusGrooming,
	}
	gov := applyGovernanceParity(
		kbapp.NewGovernanceService(stubCardReader{card: card}, gates, systemClock{}, nil, nil, nil),
		nil, coreDeps{}, dataDeps{toolIntegrity: stub},
		"secondary-ws",
	)
	action, err := gov.NextStep(context.Background(), card.ID)
	if err != nil {
		t.Fatalf("NextStep failed: %v", err)
	}
	if stub.calledWS != "secondary-ws" {
		t.Fatalf("expected tool integrity queried for secondary-ws, got %q", stub.calledWS)
	}
	if !action.Blocked {
		t.Fatalf("expected tool overlap to block action, got %+v", action)
	}
}

func TestVerdictPassConstantMatchesStackVerdictStatus(t *testing.T) {
	if string(kanban.VerdictPass) != "PASS" {
		t.Fatalf("expected VerdictPass == PASS, got %q", kanban.VerdictPass)
	}
	if !kanban.VerdictPass.Valid() {
		t.Fatal("expected VerdictPass to be valid")
	}
}

type fakeRosterLister struct{ entries []arapp.RosterEntry }

func (f fakeRosterLister) List() []arapp.RosterEntry { return f.entries }

type fakeActorGate struct{ allowSecret string }

func (g fakeActorGate) Authorize(_ context.Context, _, _, secret, _ string) bool {
	return secret == g.allowSecret
}

func TestNewVerifiedActorResolver_APIKeyAndLiveRosterOnly(t *testing.T) {
	roster := fakeRosterLister{entries: []arapp.RosterEntry{
		{SessionID: "sess-live", WorkspaceID: "ukar", Alias: "judge-bot", Online: true},
		{SessionID: "sess-offline", WorkspaceID: "ukar", Alias: "stale-bot", Online: false},
	}}
	resolve := newVerifiedActorResolver(roster, nil)

	// 1. Authenticated API key takes precedence over session header.
	reqKey := httptest.NewRequest("POST", "/", nil)
	reqKey.Header.Set("X-Ukar-Session-ID", "sess-live")
	ctx := rbac.WithAPIKeyClaims(reqKey.Context(), rbac.APIKeyClaims{KeyID: "key-123"})
	if got := resolve(reqKey.WithContext(ctx)); got != "key-123" {
		t.Fatalf("expected key-123, got %q", got)
	}

	// 2. Live roster session resolves to its alias.
	reqLive := httptest.NewRequest("POST", "/", nil)
	reqLive.Header.Set("X-Ukar-Session-ID", "sess-live")
	if got := resolve(reqLive); got != "judge-bot" {
		t.Fatalf("expected judge-bot, got %q", got)
	}

	// 3. Offline or unknown sessions fail closed to "".
	reqOffline := httptest.NewRequest("POST", "/", nil)
	reqOffline.Header.Set("X-Ukar-Session-ID", "sess-offline")
	if got := resolve(reqOffline); got != "" {
		t.Fatalf("expected empty actor for offline session, got %q", got)
	}
	reqSpoof := httptest.NewRequest("POST", "/", nil)
	reqSpoof.Header.Set("X-Ukar-Agent", "spoofed")
	if got := resolve(reqSpoof); got != "" {
		t.Fatalf("expected empty actor for unverified header, got %q", got)
	}

	// 4. IdentityGate fails closed without valid X-Ukar-Identity-Secret.
	gated := newVerifiedActorResolver(roster, fakeActorGate{allowSecret: "sec-ok"})
	reqNoSec := httptest.NewRequest("POST", "/", nil)
	reqNoSec.Header.Set("X-Ukar-Session-ID", "sess-live")
	if got := gated(reqNoSec); got != "" {
		t.Fatalf("expected empty actor without identity secret, got %q", got)
	}
	reqBadSec := httptest.NewRequest("POST", "/", nil)
	reqBadSec.Header.Set("X-Ukar-Session-ID", "sess-live")
	reqBadSec.Header.Set("X-Ukar-Identity-Secret", "wrong")
	if got := gated(reqBadSec); got != "" {
		t.Fatalf("expected empty actor with wrong identity secret, got %q", got)
	}
	reqGoodSec := httptest.NewRequest("POST", "/", nil)
	reqGoodSec.Header.Set("X-Ukar-Session-ID", "sess-live")
	reqGoodSec.Header.Set("X-Ukar-Identity-Secret", "sec-ok")
	if got := gated(reqGoodSec); got != "judge-bot" {
		t.Fatalf("expected judge-bot with valid identity secret, got %q", got)
	}

	// 5. Missing workspace_id or alias fails closed when IdentityGate is enabled.
	incompleteRoster := fakeRosterLister{entries: []arapp.RosterEntry{
		{SessionID: "sess-no-ws", Alias: "judge-bot", Online: true},
		{SessionID: "sess-no-alias", WorkspaceID: "ukar", Online: true},
	}}
	gatedIncomplete := newVerifiedActorResolver(incompleteRoster, fakeActorGate{allowSecret: "sec-ok"})
	for _, sid := range []string{"sess-no-ws", "sess-no-alias"} {
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("X-Ukar-Session-ID", sid)
		req.Header.Set("X-Ukar-Identity-Secret", "sec-ok")
		if got := gatedIncomplete(req); got != "" {
			t.Fatalf("expected empty actor for incomplete roster entry %s, got %q", sid, got)
		}
	}
}
