package kbapp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type stubGovCardReader struct{ card kanban.Card }

func (r stubGovCardReader) GetCard(_ context.Context, _ string) (kanban.Card, error) {
	return r.card, nil
}
func (r stubGovCardReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{r.card}, nil
}

type stubGovClock struct{}

func (stubGovClock) Now() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }

type stubOntoGate struct {
	OntologyGatePort
	missing []string
}

func (g stubOntoGate) CheckCardCompleteness(_ context.Context, _ string, _ kanban.Card) ([]string, error) {
	return g.missing, nil
}
func (g stubOntoGate) ClearCardDrift(_ context.Context, _ string, _ kanban.Card) (int, error) {
	return 0, nil
}

type stubOntoWorkflow struct {
	OntologyWorkflowPort
	impact DerivedOntologyImpact
	err    error
}

func (w stubOntoWorkflow) AnalyzeScopeImpact(_ context.Context, _ string, _ kanban.Card) (DerivedOntologyImpact, error) {
	return DerivedOntologyImpact{}, nil
}
func (w stubOntoWorkflow) AnalyzeDiffGate(_ context.Context, _ string, _ kanban.Card) (DerivedOntologyImpact, error) {
	return w.impact, w.err
}

func TestGovernanceValidateAndNextStep_SurfaceOntologyReviewBlockers(t *testing.T) {
	card := kanban.Card{
		ID:       "CD-135",
		Title:    "Fix tipiti cache",
		Status:   kanban.StatusDoing,
		SprintID: "SP-1",
		Agent:    "dev",
		Criteria: []kanban.Criterion{{Description: "AC1", Met: true}},
	}
	svc := NewGovernanceService(stubGovCardReader{card: card}, nil, stubGovClock{}, nil, nil, nil).
		WithOntologyGates("tipiti",
			stubOntoGate{missing: []string{"RULE-1 is planned"}},
			stubOntoWorkflow{impact: DerivedOntologyImpact{
				ConformanceErrors: []string{"onto-rules-enforced-and-verified: missing enforced_by/verified_by edge"},
			}},
		)

	act, err := svc.Validate(context.Background(), "CD-135")
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if !act.Blocked {
		t.Fatalf("expected Blocked=true when ontology gate has blockers, got %+v", act)
	}
	if act.Intent != "resolve-ontology-gate" || act.ToStatus != kanban.StatusReview {
		t.Fatalf("unexpected action intent=%q to=%q", act.Intent, act.ToStatus)
	}
	if !strings.Contains(act.Description, "RULE-1 is planned") ||
		!strings.Contains(act.Description, "onto-rules-enforced-and-verified") {
		t.Fatalf("missing blocker details in description: %s", act.Description)
	}
}
