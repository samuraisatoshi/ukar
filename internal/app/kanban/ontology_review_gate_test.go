package kbapp

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeOntoGate struct {
	missing []string
	cleared int
	ctxText string
}

func (f *fakeOntoGate) CheckCardCompleteness(context.Context, string, kanban.Card) ([]string, error) {
	return f.missing, nil
}
func (f *fakeOntoGate) ClearCardDrift(context.Context, string, kanban.Card) (int, error) {
	f.cleared++
	return 1, nil
}
func (f *fakeOntoGate) AntagonistContext(context.Context, string, []string) (string, error) {
	return f.ctxText, nil
}

func TestOntologyReviewGate_BlocksAndClearsDrift(t *testing.T) {
	store := newFakeCardRepo()
	_ = store.SaveCard(context.Background(), kanban.Card{
		ID:     "CD-G1",
		Title:  "Gate card",
		Status: kanban.StatusDoing,
		Criteria: []kanban.Criterion{
			{Description: "Rule verified", Met: true},
		},
	})
	gate := &fakeOntoGate{missing: []string{"BR-1 is still planned"}}
	svc := NewCardService(CardPorts{
		Reader: store, Writer: store, Criteria: store, Links: store,
		Board: &fakeBoardRepo{}, Gates: newFakeGateRepo(), OntologyGate: gate,
		VerdictChecker: &stubVerdictChecker{allow: true},
	}, newClock(), "ws-1")

	err := svc.Move(context.Background(), "CD-G1", kanban.StatusReview)
	if !errors.Is(err, ErrOntologyGateBlocked) {
		t.Fatalf("expected ErrOntologyGateBlocked, got %v", err)
	}

	// Clear blocker -> review -> tested clears drift.
	gate.missing = nil
	if err := svc.Move(context.Background(), "CD-G1", kanban.StatusReview); err != nil {
		t.Fatalf("expected review allowed, got %v", err)
	}
	if err := svc.Move(context.Background(), "CD-G1", kanban.StatusTested); err != nil {
		t.Fatalf("expected tested allowed, got %v", err)
	}
	if gate.cleared != 1 {
		t.Fatalf("expected drift clearance called once, got %d", gate.cleared)
	}
}

func TestEnrichAntagonistRequest_PreservesThreeFieldContract(t *testing.T) {
	if got := reflect.TypeOf(AntagonistRequest{}).NumField(); got != 3 {
		t.Fatalf("AntagonistRequest must stay 3 fields, got %d", got)
	}
	base := AntagonistRequest{ProblemContext: "balance >= 0", ResolutionPremise: "debit ok", ProducedResolution: "diff"}
	enriched := EnrichAntagonistRequest(context.Background(), "ws-1", []string{"pkg.Debit"}, base, &fakeOntoGate{ctxText: "BR-LEDGER-01"})
	if !strings.Contains(enriched.ProblemContext, "BR-LEDGER-01") || enriched.ResolutionPremise != "debit ok" {
		t.Fatalf("unexpected enriched request: %+v", enriched)
	}
}
