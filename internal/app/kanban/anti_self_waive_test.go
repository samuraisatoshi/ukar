package kbapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type stubVerdictChecker struct {
	allow bool
	calls int
}

func (s *stubVerdictChecker) HasIndependentVerdict(context.Context, string, string, string) (bool, error) {
	s.calls++
	return s.allow, nil
}

func TestIsWritablePath_BlocksReservedGovernanceMetadata(t *testing.T) {
	for _, key := range []string{
		"metadata.formal_drift_waived",
		"metadata.playbook_strict",
		"metadata.risk_tier",
		"metadata.derived_rule_refs",
		"metadata.judge_verified_by",
		"metadata.ontology.rule_refs",
		"metadata.ontology.invariant_refs",
		"metadata.FORMAL_DRIFT_WAIVED",
	} {
		if kanban.IsWritablePath(key) {
			t.Fatalf("expected %q to be blocked by IsWritablePath", key)
		}
	}
	if !kanban.IsWritablePath("metadata.notes") {
		t.Fatal("expected non-reserved metadata.notes to remain writable")
	}
}

func TestMoveForced_StillEnforcesPlaybookAndOntologyGates(t *testing.T) {
	repo := &cardMetaAdapter{fakeCardRepo: newFakeCardRepo()}
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:       "CD-MF-1",
		Title:    "Critical change",
		Status:   kanban.StatusDoing,
		Criteria: []kanban.Criterion{{Description: "AC", Met: true}},
		Metadata: map[string]string{"playbook_strict": "true"},
	})
	ontoGate := &fakeOntoGate{missing: []string{"BR-CRIT is planned"}}
	svc := NewCardService(CardPorts{
		Reader: repo, Writer: repo, Criteria: repo, Links: repo,
		Board: &fakeBoardRepo{}, Gates: newFakeGateRepo(), Metadata: repo,
		OntologyGate: ontoGate,
	}, newClock(), "ukar")

	err := svc.MoveForced(context.Background(), "CD-MF-1")
	if err == nil {
		t.Fatal("expected MoveForced to enforce playbook gate")
	}
	// Clear playbook by removing metadata and verify OntologyGate still blocks MoveForced.
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:       "CD-MF-1",
		Title:    "Critical change",
		Status:   kanban.StatusDoing,
		Criteria: []kanban.Criterion{{Description: "AC", Met: true}},
	})
	err = svc.MoveForced(context.Background(), "CD-MF-1")
	if !errors.Is(err, ErrOntologyGateBlocked) {
		t.Fatalf("expected MoveForced to still enforce OntologyGate, got %v", err)
	}
}

func TestSkipGateAndFormalDriftWaiver_BlockAuthorSelfWaive(t *testing.T) {
	repo := &cardMetaAdapter{fakeCardRepo: newFakeCardRepo()}
	_ = repo.SaveCard(context.Background(), kanban.Card{
		ID:     "CD-SW-1",
		Title:  "Auth fix",
		Agent:  "author-bot",
		Status: kanban.StatusDoing,
	})
	gates := newFakeGateRepo()
	gov := NewGovernanceService(repo, gates, newClock(), nil, nil, nil)
	if err := gov.SkipGateWithActor(context.Background(), "CD-SW-1", "review", "tests", "", "no actor"); !errors.Is(err, kanban.ErrSelfWaiveForbidden) {
		t.Fatalf("expected ErrSelfWaiveForbidden for empty-actor gate-skip, got %v", err)
	}
	if err := gov.SkipGateWithActor(context.Background(), "CD-SW-1", "review", "tests", "author-bot", "skip"); !errors.Is(err, kanban.ErrSelfWaiveForbidden) {
		t.Fatalf("expected ErrSelfWaiveForbidden for author gate-skip, got %v", err)
	}
	if err := gov.SkipGateWithActor(context.Background(), "CD-SW-1", "review", "tests", "judge-bot", "approved waiver"); err != nil {
		t.Fatalf("expected independent judge gate-skip allowed, got %v", err)
	}

	svc := NewCardService(CardPorts{
		Reader: repo, Writer: repo, Criteria: repo, Links: repo,
		Board: &fakeBoardRepo{}, Gates: gates, Metadata: repo,
	}, newClock(), "ukar")
	if err := svc.WaiveFormalDrift(context.Background(), "CD-SW-1", "author-bot", "self"); !errors.Is(err, kanban.ErrSelfWaiveForbidden) {
		t.Fatalf("expected ErrSelfWaiveForbidden for author drift waive, got %v", err)
	}
	if err := svc.WaiveFormalDrift(context.Background(), "CD-SW-1", "human-owner", "docs-only"); err != nil {
		t.Fatalf("expected human drift waive allowed, got %v", err)
	}
}

func TestClearCardOntologyDrift_RequiresIndependentVerdict(t *testing.T) {
	ontoGate := &fakeOntoGate{}
	vc := &stubVerdictChecker{allow: false}
	svc := NewCardService(CardPorts{
		OntologyGate:   ontoGate,
		VerdictChecker: vc,
	}, newClock(), "ukar")

	// Blocked when VerdictChecker is nil (fail-closed).
	nilSvc := NewCardService(CardPorts{OntologyGate: ontoGate}, newClock(), "ukar")
	nilSvc.clearCardOntologyDrift(context.Background(), kanban.Card{ID: "CD-1", Agent: "author"})
	if ontoGate.cleared != 0 {
		t.Fatalf("expected drift not cleared when VerdictChecker is nil, got %d", ontoGate.cleared)
	}
	// Blocked by VerdictChecker == false.
	svc.clearCardOntologyDrift(context.Background(), kanban.Card{ID: "CD-1", Agent: "author"})
	if ontoGate.cleared != 0 {
		t.Fatalf("expected drift not cleared without independent verdict, got %d", ontoGate.cleared)
	}
	// Blocked when metadata judge equals author.
	vc.allow = true
	svc.clearCardOntologyDrift(context.Background(), kanban.Card{
		ID:       "CD-1",
		Agent:    "author",
		Metadata: map[string]string{"judge_verified_by": "author"},
	})
	if ontoGate.cleared != 0 {
		t.Fatalf("expected drift not cleared when judge == author, got %d", ontoGate.cleared)
	}
	// Allowed when judge differs and VerdictChecker allows.
	svc.clearCardOntologyDrift(context.Background(), kanban.Card{
		ID:       "CD-1",
		Agent:    "author",
		Metadata: map[string]string{"judge_verified_by": "judge"},
	})
	if ontoGate.cleared != 1 {
		t.Fatalf("expected drift cleared with independent verdict, got %d", ontoGate.cleared)
	}
}

func TestEpicAdversarialGate_EnrichesWithOntologyContext(t *testing.T) {
	svc, spy := newGateFixture(t, []string{"internal/domain/billing.go"}, `{"refuted":false,"findings":[],"confidence":0.95}`)
	svc.WithOntologyGate("ws-1", &fakeOntoGate{ctxText: "- [business_rule] BR-LEDGER-01: Ledger must balance"})
	if _, err := svc.Evaluate(context.Background(), "EP-1"); err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !strings.Contains(spy.lastReq.Prompt, "BR-LEDGER-01") {
		t.Fatalf("expected ontology rule injected into antagonist prompt, got %s", spy.lastReq.Prompt)
	}
}
