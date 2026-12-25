package main

import (
	"context"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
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
		dataDeps{toolIntegrity: stub},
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
