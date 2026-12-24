package kbapp

import (
	"context"
	"errors"
	"testing"
	"time"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// gateInferenceSpy is a minimal inference.LocalInference double, local to this
// file: antagonistSpy (antagonist_service_test.go) lives in package
// kbapp_test, not reachable from this file's package kbapp.
type gateInferenceSpy struct {
	response string
	calls    int
	lastReq  inference.CompletionRequest
}

func (s *gateInferenceSpy) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	s.calls++
	s.lastReq = req
	return s.response, nil
}

// fakeArtifactRepo is a minimal domain.ArtifactRepository double for
// LedgerService — only ListByEpic is exercised by EpicAdversarialGateService.
type fakeArtifactRepo struct{ byEpic map[string][]string }

func (f *fakeArtifactRepo) RecordArtifacts(_ context.Context, _, _ string, _ []string, _ time.Time) error {
	return nil
}
func (f *fakeArtifactRepo) ListByCard(_ context.Context, _ string) ([]string, error) { return nil, nil }
func (f *fakeArtifactRepo) ListByEpic(_ context.Context, epicID string) ([]string, error) {
	return f.byEpic[epicID], nil
}

var _ domain.ArtifactRepository = (*fakeArtifactRepo)(nil)

func newGateFixture(t *testing.T, artifacts []string, resp string) (*EpicAdversarialGateService, *gateInferenceSpy) {
	t.Helper()
	epics := &fakeEpicRepo{epics: map[string]kanban.Epic{
		"EP-1": {ID: "EP-1", Title: "Test epic", Description: "epic description"},
	}}
	cards := newFakeCardRepo()
	cards.cards["CD-1"] = kanban.Card{ID: "CD-1", EpicID: "EP-1", SprintID: "SP-1", Status: kanban.StatusDone}
	sprints := &fakeSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1", Invariants: []string{"suportar múltiplos segmentos de indústria CPG", "nunca hardcode de enum específico"}},
	}}
	ledger := acapp.NewLedgerService(&fakeArtifactRepo{byEpic: map[string][]string{"EP-1": artifacts}}, cards, newClock())
	spy := &gateInferenceSpy{response: resp}
	antagonist := NewAntagonistService(spy)
	return NewEpicAdversarialGateService(epics, cards, sprints, ledger, antagonist), spy
}

func TestEpicAdversarialGate_NoInvariantsNoArtifacts_ClearsWithoutCallingAntagonist(t *testing.T) {
	epics := &fakeEpicRepo{epics: map[string]kanban.Epic{"EP-EMPTY": {ID: "EP-EMPTY", Title: "Empty"}}}
	cards := newFakeCardRepo()
	sprints := &fakeSprintRepo{sprints: map[string]kanban.Sprint{}}
	ledger := acapp.NewLedgerService(&fakeArtifactRepo{byEpic: map[string][]string{}}, cards, newClock())
	spy := &gateInferenceSpy{response: `{"refuted":true,"findings":["should never be reached"],"confidence":0.9}`}
	svc := NewEpicAdversarialGateService(epics, cards, sprints, ledger, NewAntagonistService(spy))

	verdict, err := svc.Evaluate(context.Background(), "EP-EMPTY")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !verdict.Cleared() {
		t.Fatalf("verdict = %+v, want Cleared()==true", verdict)
	}
	if spy.calls != 0 {
		t.Fatalf("antagonist called %d times, want 0 (nothing to attack)", spy.calls)
	}
}

func TestEpicAdversarialGate_WithInvariantsAndArtifacts_Refuted(t *testing.T) {
	svc, spy := newGateFixture(t, []string{"internal/app/x.go", "internal/app/y.go"},
		`{"refuted":true,"findings":["hardcode de industry enum encontrado em x.go"],"confidence":0.9}`)

	verdict, err := svc.Evaluate(context.Background(), "EP-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !verdict.IsRefuted() {
		t.Fatalf("verdict = %+v, want IsRefuted()==true", verdict)
	}
	if spy.calls != 1 {
		t.Fatalf("antagonist called %d times, want 1", spy.calls)
	}
	if want := "Epic EP-1: Test epic"; !contains(spy.lastReq.Prompt, want) {
		t.Fatalf("prompt missing epic identity %q: %s", want, spy.lastReq.Prompt)
	}
	if !contains(spy.lastReq.Prompt, "suportar múltiplos segmentos de indústria CPG") {
		t.Fatalf("prompt missing sprint invariant: %s", spy.lastReq.Prompt)
	}
	if !contains(spy.lastReq.Prompt, "internal/app/x.go") {
		t.Fatalf("prompt missing recorded artifact: %s", spy.lastReq.Prompt)
	}
}

func TestEpicAdversarialGate_WithInvariantsAndArtifacts_NotRefuted(t *testing.T) {
	svc, spy := newGateFixture(t, []string{"internal/app/x.go"}, `{"refuted":false,"findings":[],"confidence":0.8}`)

	verdict, err := svc.Evaluate(context.Background(), "EP-1")
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !verdict.Cleared() {
		t.Fatalf("verdict = %+v, want Cleared()==true", verdict)
	}
	if spy.calls != 1 {
		t.Fatalf("antagonist called %d times, want 1", spy.calls)
	}
}

// Regression guard (CD-EPIC-GATE-STALE-SPRINT-REF): a card referencing a
// sprint that was later deleted must not fail epic-complete entirely — the
// sprint's invariants are simply skipped, same fail-open treatment other
// governance side-lookups in this codebase already get.
func TestEpicAdversarialGate_CardWithDeletedSprint_SkipsItInsteadOfFailing(t *testing.T) {
	epics := &fakeEpicRepo{epics: map[string]kanban.Epic{"EP-ORPHAN": {ID: "EP-ORPHAN", Title: "Has orphan sprint ref"}}}
	cards := newFakeCardRepo()
	cards.cards["CD-LIVE"] = kanban.Card{ID: "CD-LIVE", EpicID: "EP-ORPHAN", SprintID: "SP-LIVE", Status: kanban.StatusDone}
	cards.cards["CD-ORPHAN"] = kanban.Card{ID: "CD-ORPHAN", EpicID: "EP-ORPHAN", SprintID: "SP-DELETED", Status: kanban.StatusDone}
	sprints := &fakeSprintRepo{sprints: map[string]kanban.Sprint{
		"SP-LIVE": {ID: "SP-LIVE", Invariants: []string{"invariant from the sprint that still exists"}},
		// SP-DELETED intentionally absent -- fakeSprintRepo.GetSprint returns kanban.ErrNotFound for it.
	}}
	ledger := acapp.NewLedgerService(&fakeArtifactRepo{byEpic: map[string][]string{"EP-ORPHAN": {"internal/app/z.go"}}}, cards, newClock())
	spy := &gateInferenceSpy{response: `{"refuted":false,"findings":[],"confidence":0.8}`}
	svc := NewEpicAdversarialGateService(epics, cards, sprints, ledger, NewAntagonistService(spy))

	verdict, err := svc.Evaluate(context.Background(), "EP-ORPHAN")
	if err != nil {
		t.Fatalf("Evaluate must not fail because one of two sprints was deleted: %v", err)
	}
	if !verdict.Cleared() {
		t.Fatalf("verdict = %+v, want Cleared()==true", verdict)
	}
	if !contains(spy.lastReq.Prompt, "invariant from the sprint that still exists") {
		t.Fatalf("prompt missing the live sprint's invariant: %s", spy.lastReq.Prompt)
	}
}

// fakeFailingSprintRepo simulates a real infrastructure error (not a missing
// row) so collectInvariants' fail-open path can be proven NOT to swallow it.
type fakeFailingSprintRepo struct{ err error }

func (f *fakeFailingSprintRepo) GetSprint(context.Context, string) (kanban.Sprint, error) {
	return kanban.Sprint{}, f.err
}
func (f *fakeFailingSprintRepo) ListSprints(context.Context) ([]kanban.Sprint, error) {
	return nil, f.err
}
func (f *fakeFailingSprintRepo) ListSprintsFiltered(context.Context, kanban.SprintStatus, string, int, int) ([]kanban.Sprint, int, error) {
	return nil, 0, f.err
}
func (f *fakeFailingSprintRepo) SaveSprint(context.Context, kanban.Sprint) error     { return f.err }
func (f *fakeFailingSprintRepo) AddDependency(context.Context, string, string) error { return f.err }
func (f *fakeFailingSprintRepo) RemoveDependency(context.Context, string, string) error {
	return f.err
}
func (f *fakeFailingSprintRepo) AddInvariant(context.Context, string, string) error { return f.err }
func (f *fakeFailingSprintRepo) RemoveInvariant(context.Context, string, string) error {
	return f.err
}

func TestEpicAdversarialGate_RealSprintLookupError_StillFails(t *testing.T) {
	epics := &fakeEpicRepo{epics: map[string]kanban.Epic{"EP-DBDOWN": {ID: "EP-DBDOWN", Title: "Infra error"}}}
	cards := newFakeCardRepo()
	cards.cards["CD-X"] = kanban.Card{ID: "CD-X", EpicID: "EP-DBDOWN", SprintID: "SP-X", Status: kanban.StatusDone}
	sprints := &fakeFailingSprintRepo{err: errors.New("connection refused")}
	ledger := acapp.NewLedgerService(&fakeArtifactRepo{byEpic: map[string][]string{}}, cards, newClock())
	svc := NewEpicAdversarialGateService(epics, cards, sprints, ledger, NewAntagonistService(&gateInferenceSpy{}))

	if _, err := svc.Evaluate(context.Background(), "EP-DBDOWN"); err == nil {
		t.Fatal("Evaluate must still fail on a real infra error, fail-open only applies to ErrNotFound")
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
