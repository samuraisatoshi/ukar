package kbapp

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeOntologyBriefPort struct {
	brief string
}

func (f fakeOntologyBriefPort) QueryBrief(_ context.Context, _, _, _ string, _ int) (string, error) {
	return f.brief, nil
}

func TestGovernanceService_NextStepIncludesOntologyBriefInBacklogAndGrooming(t *testing.T) {
	cr := newFakeCardRepo()
	cBacklog, err := kanban.NewCard("CD-1", "ws-1", "Implement ontology", "Desc", kanban.PriorityHigh, newClock().Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = cr.SaveCard(context.Background(), cBacklog)

	cGroom, err := kanban.NewCard("CD-2", "ws-1", "Groom card", "Desc", kanban.PriorityHigh, newClock().Now(), []kanban.Criterion{
		{Description: "AC1"}, {Description: "AC2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cGroom.Status = kanban.StatusGrooming
	cGroom.ScopeDoc = "12-Scope-Docs/CD-2.md"
	_ = cr.SaveCard(context.Background(), cGroom)

	gov := NewGovernanceService(cr, newFakeGateRepo(), newClock(), nil, nil, nil).
		WithOntologyContext(fakeOntologyBriefPort{brief: "ontology-context: [business_rule] BR-1 (Check TBox)"})

	act1, err := gov.NextStep(context.Background(), "CD-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act1.Advisory, "BR-1") {
		t.Fatalf("expected ontology brief in backlog advisory, got %q", act1.Advisory)
	}

	act2, err := gov.NextStep(context.Background(), "CD-2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(act2.Advisory, "BR-1") {
		t.Fatalf("expected ontology brief in grooming advisory, got %q", act2.Advisory)
	}
}
