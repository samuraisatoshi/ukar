package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func newCardSvc() (*CardService, *fakeCardRepo, *fakeBoardRepo, *fakeGateRepo) {
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{
		board: kanban.Board{Columns: []kanban.Column{
			{Status: kanban.StatusDoing, Title: "Doing", Limit: 3},
		}},
		counts: map[kanban.CardStatus]int{},
	}
	gr := newFakeGateRepo()
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr, Board: br, Gates: gr,
	}, newClock(), "ws-test")
	return svc, cr, br, gr
}

// testedCard returns a card in tested with all criteria met, ready for done.
func testedCard(id string) kanban.Card {
	c := groomedReadyCard(id)
	c.Status = kanban.StatusTested
	for i := range c.Criteria {
		c.Criteria[i].Met = true
	}
	return c
}

func groomedReadyCard(id string) kanban.Card {
	c, _ := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(),
		[]kanban.Criterion{{Description: "a"}, {Description: "b"}})
	c.ScopeDoc = "x.md"
	c.SprintID = "SP-1"
	c.Agent = "dev"
	c.Status = kanban.StatusReady
	return c
}

func TestCardServiceCreateAndMoveValid(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	if _, err := svc.Create(ctx, "ws-test", "CD-1", "Title", "[[d]]", kanban.PriorityHigh, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	if cr.cards["CD-1"].Status != kanban.StatusBacklog {
		t.Error("created card must start in backlog")
	}
	// backlog -> grooming is valid.
	if err := svc.Move(ctx, "CD-1", kanban.StatusGrooming); err != nil {
		t.Fatalf("valid move: %v", err)
	}
}

func TestCardServiceInvalidTransition(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	c, _ := kanban.NewCard("CD-2", "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
	_ = cr.SaveCard(ctx, c) // backlog
	// backlog -> done is not allowed.
	if err := svc.Move(ctx, "CD-2", kanban.StatusDone); !errors.Is(err, kanban.ErrInvalidTransition) {
		t.Errorf("want ErrInvalidTransition, got %v", err)
	}
}

func TestCardServiceDoingPreconditions(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// Ready but ungroomed/no sprint/agent -> precondition error.
	c, _ := kanban.NewCard("CD-3", "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
	c.Status = kanban.StatusReady
	_ = cr.SaveCard(ctx, c)
	if err := svc.Move(ctx, "CD-3", kanban.StatusDoing); !errors.Is(err, kanban.ErrNotGroomed) {
		t.Errorf("want ErrNotGroomed, got %v", err)
	}

	// Fully ready -> doing succeeds and stamps StartedAt.
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-4"))
	if err := svc.Move(ctx, "CD-4", kanban.StatusDoing); err != nil {
		t.Fatalf("ready->doing: %v", err)
	}
	got := cr.cards["CD-4"]
	if got.Status != kanban.StatusDoing || got.StartedAt.IsZero() {
		t.Errorf("doing not stamped: %+v", got)
	}
}

func TestCardServiceWIPEnforcement(t *testing.T) {
	svc, cr, br, _ := newCardSvc()
	ctx := context.Background()
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-5"))

	// Column limit 3, already 3 in doing -> admitting a 4th exceeds.
	br.counts[kanban.StatusDoing] = 3
	if err := svc.Move(ctx, "CD-5", kanban.StatusDoing); !errors.Is(err, kanban.ErrWipExceeded) {
		t.Errorf("want ErrWipExceeded, got %v", err)
	}

	// At 2, admitting the 3rd is allowed.
	br.counts[kanban.StatusDoing] = 2
	if err := svc.Move(ctx, "CD-5", kanban.StatusDoing); err != nil {
		t.Errorf("3rd card should be allowed: %v", err)
	}
}

func TestCardService_WIP_Review(t *testing.T) {
	ctx := context.Background()
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{
		board: kanban.Board{Columns: []kanban.Column{
			{Status: kanban.StatusReview, Title: "Review", Limit: 1},
		}},
		counts: map[kanban.CardStatus]int{},
	}
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr, Board: br, Gates: newFakeGateRepo(),
	}, newClock(), "ws-test")

	// A card in doing is structurally eligible to move to review.
	c := groomedReadyCard("CD-R")
	c.Status = kanban.StatusDoing
	_ = cr.SaveCard(ctx, c)

	// Review limit 1, already one card in review -> admitting a 2nd exceeds.
	br.counts[kanban.StatusReview] = 1
	if err := svc.Move(ctx, "CD-R", kanban.StatusReview); !errors.Is(err, kanban.ErrWipExceeded) {
		t.Errorf("want ErrWipExceeded for review column, got %v", err)
	}
	if cr.cards["CD-R"].Status == kanban.StatusReview {
		t.Error("card must not enter review when the column is at its WIP limit")
	}

	// With review empty, the move into review is admitted — but at least one AC
	// must be met (review gate). Mark the first criterion before the move.
	br.counts[kanban.StatusReview] = 0
	c.Criteria[0].Met = true
	_ = cr.SaveCard(ctx, c)
	if err := svc.Move(ctx, "CD-R", kanban.StatusReview); err != nil {
		t.Errorf("review move should succeed under the limit: %v", err)
	}
	if cr.cards["CD-R"].Status != kanban.StatusReview {
		t.Errorf("card should be in review, got %s", cr.cards["CD-R"].Status)
	}
}

func TestCardServiceDoneCriteriaNotMet(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// Card in tested with an unmet criterion -> done is refused.
	c := testedCard("CD-6")
	c.Criteria[1].Met = false
	_ = cr.SaveCard(ctx, c)
	if err := svc.Move(ctx, "CD-6", kanban.StatusDone); !errors.Is(err, kanban.ErrCriteriaNotMet) {
		t.Errorf("want ErrCriteriaNotMet, got %v", err)
	}
	if cr.cards["CD-6"].Status != kanban.StatusTested {
		t.Error("card must stay in tested when criteria unmet")
	}
}

func TestCardServiceDoneGateBlocks(t *testing.T) {
	svc, cr, _, gr := newCardSvc()
	ctx := context.Background()

	// Criteria met but a pending gate blocks -> ErrGateNotMet.
	_ = cr.SaveCard(ctx, testedCard("CD-7"))
	g, _ := kanban.NewGate("CD-7", "tested", "build", "", true, nil) // pending => Blocks()

	_ = gr.SaveGate(ctx, g)
	if err := svc.Move(ctx, "CD-7", kanban.StatusDone); !errors.Is(err, kanban.ErrGateNotMet) {
		t.Errorf("want ErrGateNotMet, got %v", err)
	}
	if cr.cards["CD-7"].Status != kanban.StatusTested {
		t.Error("card must stay in tested when a gate blocks")
	}
}

// TestCardServiceDoneGateNilGatesPortRefusesNotPanics guards against a real
// regression: checkDoneGate called s.ports.Gates.ListGates unconditionally,
// so a CardService wired without a Gates port (nil interface) panicked with
// a nil-pointer dereference on tested->done instead of refusing gracefully —
// contradicting checkDoneGate's own doc comment ("when it is not wired, the
// move is refused as unmet"). Caught via a real Postgres integration test
// (CD-PGINT-FIX) whose kbStack test helper had never wired Gates at all.
func TestCardServiceDoneGateNilGatesPortRefusesNotPanics(t *testing.T) {
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{board: kanban.Board{Columns: []kanban.Column{}}, counts: map[kanban.CardStatus]int{}}
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr, Board: br, // Gates deliberately nil
	}, newClock(), "ws-test")
	ctx := context.Background()

	_ = cr.SaveCard(ctx, testedCard("CD-NILGATES"))
	if err := svc.Move(ctx, "CD-NILGATES", kanban.StatusDone); !errors.Is(err, kanban.ErrGateNotMet) {
		t.Errorf("want ErrGateNotMet (refused gracefully), got %v", err)
	}
	if cr.cards["CD-NILGATES"].Status != kanban.StatusTested {
		t.Error("card must stay in tested when the Gates port is nil")
	}
}

// TestCardServiceDoneGateNilGatesPortWithStaleScopeDocRefusesNotPanics guards
// a second path to the same nil-pointer class of bug: checkScopeDocFreshness
// (scope_doc_freshness.go) ALSO calls s.ports.Gates.SaveGate unconditionally
// on a stale scope doc, so placing the nil-Gates guard after the
// checkScopeDocFreshness call (as the first fix did) still panics whenever
// ScopeDocFreshness is wired and reports a stale doc. The guard must run
// before checkScopeDocFreshness, not just before ListGates.
func TestCardServiceDoneGateNilGatesPortWithStaleScopeDocRefusesNotPanics(t *testing.T) {
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{board: kanban.Board{Columns: []kanban.Column{}}, counts: map[kanban.CardStatus]int{}}
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr, Board: br, // Gates deliberately nil
		ScopeDocFreshness: &fakeFreshness{fresh: false, source: "vault/scope.md"}, // stale doc
	}, newClock(), "ws-test")
	ctx := context.Background()

	_ = cr.SaveCard(ctx, testedCard("CD-NILGATES-STALE"))
	if err := svc.Move(ctx, "CD-NILGATES-STALE", kanban.StatusDone); !errors.Is(err, kanban.ErrGateNotMet) {
		t.Errorf("want ErrGateNotMet (refused gracefully before touching Gates), got %v", err)
	}
}

func TestCardServiceDoneSucceeds(t *testing.T) {
	svc, cr, _, gr := newCardSvc()
	ctx := context.Background()

	// Criteria met and the only gate has passed -> done succeeds.
	_ = cr.SaveCard(ctx, testedCard("CD-8"))
	g, _ := kanban.NewGate("CD-8", "tested", "build", "", true, nil)

	g.Status = kanban.GatePassed
	_ = gr.SaveGate(ctx, g)
	if err := svc.Move(ctx, "CD-8", kanban.StatusDone); err != nil {
		t.Fatalf("tested->done should succeed: %v", err)
	}
	if cr.cards["CD-8"].Status != kanban.StatusDone {
		t.Errorf("card should be done, got %s", cr.cards["CD-8"].Status)
	}
}

func TestDependsOn_SelfLoop(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))

	if err := svc.DependsOn(ctx, "CD-A", "CD-A"); !errors.Is(err, kanban.ErrSelfDependency) {
		t.Errorf("want ErrSelfDependency, got %v", err)
	}
	if len(cr.cards["CD-A"].DependsOn) != 0 {
		t.Error("self-dependency must not be persisted")
	}
}

func TestDependsOn_Cycle(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-B"))

	// A depends on B is fine.
	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B should succeed: %v", err)
	}
	// B depends on A would close the cycle A->B->A.
	if err := svc.DependsOn(ctx, "CD-B", "CD-A"); !errors.Is(err, kanban.ErrDependencyCycle) {
		t.Errorf("want ErrDependencyCycle, got %v", err)
	}
	if len(cr.cards["CD-B"].DependsOn) != 0 {
		t.Error("cyclic dependency must not be persisted")
	}
}

func TestMove_DependencyOpen(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// B sits in backlog; A is fully ready and depends on B.
	b := groomedReadyCard("CD-B")
	b.Status = kanban.StatusBacklog
	_ = cr.SaveCard(ctx, b)
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))
	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}

	if err := svc.Move(ctx, "CD-A", kanban.StatusDoing); !errors.Is(err, kanban.ErrDependencyOpen) {
		t.Errorf("want ErrDependencyOpen, got %v", err)
	}
	if cr.cards["CD-A"].Status == kanban.StatusDoing {
		t.Error("card must not enter doing with an open dependency")
	}
}

func TestMove_DependencyDone(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// B is done; A is fully ready and depends on B -> the move succeeds.
	b := groomedReadyCard("CD-B")
	b.Status = kanban.StatusDone
	_ = cr.SaveCard(ctx, b)
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))
	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}

	if err := svc.Move(ctx, "CD-A", kanban.StatusDoing); err != nil {
		t.Fatalf("ready card with done dependency should start: %v", err)
	}
	if cr.cards["CD-A"].Status != kanban.StatusDoing {
		t.Errorf("card should be doing, got %s", cr.cards["CD-A"].Status)
	}
}

func TestRemoveDependency_UnblocksMove(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()

	// B is stuck in backlog; A depends on it and cannot start.
	b := groomedReadyCard("CD-B")
	b.Status = kanban.StatusBacklog
	_ = cr.SaveCard(ctx, b)
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))
	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}
	if err := svc.Move(ctx, "CD-A", kanban.StatusDoing); !errors.Is(err, kanban.ErrDependencyOpen) {
		t.Fatalf("want ErrDependencyOpen before removal, got %v", err)
	}

	// Removing the stale dependency lets the card start.
	if err := svc.RemoveDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("RemoveDependency: %v", err)
	}
	if err := svc.Move(ctx, "CD-A", kanban.StatusDoing); err != nil {
		t.Fatalf("card should start once the dependency is removed: %v", err)
	}
	if cr.cards["CD-A"].Status != kanban.StatusDoing {
		t.Errorf("card should be doing, got %s", cr.cards["CD-A"].Status)
	}
}

func TestRemoveDependency_Idempotent(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-A"))
	_ = cr.SaveCard(ctx, groomedReadyCard("CD-B"))
	if err := svc.DependsOn(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("A->B: %v", err)
	}

	if err := svc.RemoveDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("first removal: %v", err)
	}
	// Removing the same link a second time must not error (idempotent).
	if err := svc.RemoveDependency(ctx, "CD-A", "CD-B"); err != nil {
		t.Fatalf("second removal should be a no-op, got: %v", err)
	}
	if len(cr.cards["CD-A"].DependsOn) != 0 {
		t.Error("dependency should have been removed")
	}
}

func TestRemoveDependency_NonexistentCard_NoError(t *testing.T) {
	svc, _, _, _ := newCardSvc()
	ctx := context.Background()

	// The card was never created (deleted or reassigned to another workspace) —
	// removal must still succeed, not surface a 404: there is nothing to undo,
	// and the caller's intent (this dependency should not exist) already holds.
	if err := svc.RemoveDependency(ctx, "CD-MISSING", "CD-ALSO-MISSING"); err != nil {
		t.Errorf("removing a dependency on a nonexistent card should not error, got: %v", err)
	}
}

func TestCardServiceTranspileLenses(t *testing.T) {
	svc, cr, _, gr := newCardSvc()
	ctx := context.Background()
	c := groomedReadyCard("CD-A")
	c.Criteria[0].Met = true
	c.GitPhase = kanban.GitPhase("branch")
	c.Branch = "feature/CD-A"
	_ = cr.SaveCard(ctx, c)
	g, _ := kanban.NewGate("CD-A", "build", "compile", "", true, nil)
	g.Status = kanban.GatePassed
	_ = gr.SaveGate(ctx, g)

	cm := transpileMap(t, svc, "CD-A", "core", false)
	if cm["met_count"] != 1 || cm["criteria_count"] != 2 {
		t.Errorf("core counts wrong: %v", cm)
	}
	if _, ok := cm["description"]; ok {
		t.Errorf("core lens must not expose description")
	}

	gm := transpileMap(t, svc, "CD-A", "grooming", false)
	if _, ok := gm["criteria"]; !ok {
		t.Errorf("grooming lens must expose criteria")
	}

	hm := transpileMap(t, svc, "CD-A", "handoff", false)
	if hm["gates_total"] != 1 || hm["gates_met"] != 1 || hm["branch"] != "feature/CD-A" {
		t.Errorf("handoff lens wrong: %v", hm)
	}

	gitm := transpileMap(t, svc, "CD-A", "git", false)
	if gitm["git_phase"] != "branch" {
		t.Errorf("git lens wrong: %v", gitm)
	}
	if _, ok := gitm["title"]; ok {
		t.Errorf("git lens must not expose title")
	}

	if _, err := svc.Transpile(ctx, "CD-A", "bogus", false); !errors.Is(err, kanban.ErrUnknownLens) {
		t.Errorf("unknown lens should return ErrUnknownLens, got %v", err)
	}
}

func TestCardServiceTranspileExpandRefs(t *testing.T) {
	svc, cr, _, _ := newCardSvc()
	ctx := context.Background()
	dep := groomedReadyCard("CD-DEP")
	dep.Title = "dependency"
	_ = cr.SaveCard(ctx, dep)
	c := groomedReadyCard("CD-A")
	c.DependsOn = []string{"CD-DEP"}
	_ = cr.SaveCard(ctx, c)

	m := transpileMap(t, svc, "CD-A", "core", true)
	refs, ok := m["refs"].([]map[string]interface{})
	if !ok || len(refs) != 1 {
		t.Fatalf("expected one ref, got %v", m["refs"])
	}
	if refs[0]["id"] != "CD-DEP" || refs[0]["title"] != "dependency" {
		t.Errorf("ref projection wrong: %v", refs[0])
	}
}

func transpileMap(t *testing.T, svc *CardService, id, lens string, expand bool) map[string]interface{} {
	t.Helper()
	v, err := svc.Transpile(context.Background(), id, lens, expand)
	if err != nil {
		t.Fatalf("transpile %s: %v", lens, err)
	}
	return v.(map[string]interface{})
}

// ── CD-617: ownership validation tests ───────────────────────────────────────

func newCardSvcWithOwnership() (*CardService, *fakeCardRepo, *fakeEpicRepo, *fakeSprintRepo) {
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{board: kanban.Board{Columns: []kanban.Column{}}, counts: map[kanban.CardStatus]int{}}
	gr := newFakeGateRepo()
	er := newFakeEpicRepo()
	sr := newFakeSprintRepo()
	svc := NewCardService(CardPorts{
		Reader: cr, Writer: cr, Criteria: cr, Links: cr,
		Board: br, Gates: gr, Epics: er, Sprints: sr,
	}, newClock(), "ws-test")
	return svc, cr, er, sr
}

func TestAssignEpic_EpicInSameWorkspace_Allowed(t *testing.T) {
	svc, cr, er, _ := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	er.epics["EP-1"] = kanban.Epic{ID: "EP-1"}

	if err := svc.AssignEpic(ctx, "CD-1", "EP-1"); err != nil {
		t.Fatalf("epic in same workspace must be assignable: %v", err)
	}
}

func TestAssignEpic_EpicNotInWorkspace_Denied(t *testing.T) {
	svc, cr, _, _ := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	// epic repo is empty — epic from another workspace

	err := svc.AssignEpic(ctx, "CD-1", "EP-OTHER")
	if !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("epic not in workspace must return ErrNotFound, got: %v", err)
	}
}

func TestAssignSprint_SprintInSameWorkspace_Allowed(t *testing.T) {
	svc, cr, _, sr := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	sr.sprints["SP-1"] = kanban.Sprint{ID: "SP-1"}

	if err := svc.AssignSprint(ctx, "CD-1", "SP-1"); err != nil {
		t.Fatalf("sprint in same workspace must be assignable: %v", err)
	}
}

func TestAssignSprint_SprintNotInWorkspace_Denied(t *testing.T) {
	svc, cr, _, _ := newCardSvcWithOwnership()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusBacklog)
	// sprint repo is empty

	err := svc.AssignSprint(ctx, "CD-1", "SP-OTHER")
	if !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("sprint not in workspace must return ErrNotFound, got: %v", err)
	}
}
