package kanban

import (
	"strings"
	"testing"
	"time"
)

// TestCanMoveTruthTable exercises the full transition matrix: every (from, to)
// pair across all statuses is checked against the expected allow/deny outcome.
func TestCanMoveTruthTable(t *testing.T) {
	all := []CardStatus{
		StatusBacklog, StatusGrooming, StatusReady, StatusDoing,
		StatusReview, StatusBlocked, StatusTested, StatusDone, StatusDiscarded,
	}
	allowed := map[CardStatus]map[CardStatus]bool{
		StatusBacklog:   {StatusGrooming: true, StatusDiscarded: true},
		StatusGrooming:  {StatusReady: true, StatusBacklog: true, StatusDiscarded: true},
		StatusReady:     {StatusDoing: true, StatusBacklog: true, StatusDiscarded: true},
		StatusDoing:     {StatusReview: true, StatusBlocked: true, StatusDiscarded: true},
		StatusReview:    {StatusTested: true, StatusDoing: true, StatusBlocked: true},
		StatusBlocked:   {StatusDoing: true, StatusReady: true, StatusDiscarded: true},
		StatusTested:    {StatusDone: true, StatusDoing: true},
		StatusDone:      {},
		StatusDiscarded: {},
	}

	for _, from := range all {
		for _, to := range all {
			want := allowed[from][to]
			if got := CanMove(from, to); got != want {
				t.Errorf("CanMove(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestCanMoveRejectsInvalidStatus(t *testing.T) {
	if CanMove("bogus", StatusDoing) {
		t.Error("expected invalid from-status to be rejected")
	}
	if CanMove(StatusBacklog, "bogus") {
		t.Error("expected invalid to-status to be rejected")
	}
}

func TestAllowedTransitionsIsCopy(t *testing.T) {
	got := AllowedTransitions(StatusBacklog)
	if len(got) != 2 {
		t.Fatalf("expected 2 transitions from backlog, got %d", len(got))
	}
	got[0] = "mutated"
	if AllowedTransitions(StatusBacklog)[0] == "mutated" {
		t.Error("AllowedTransitions must return a defensive copy")
	}
}

func TestIsTerminal(t *testing.T) {
	if !IsTerminal(StatusDone) || !IsTerminal(StatusDiscarded) {
		t.Error("done and discarded must be terminal")
	}
	if IsTerminal(StatusDoing) {
		t.Error("doing must not be terminal")
	}
}

func TestNextStepProgression(t *testing.T) {
	now := time.Unix(0, 0)
	groomed := []Criterion{{Description: "a"}, {Description: "b"}}

	// Backlog -> recommends grooming.
	c, _ := NewCard("CD-1", "", "t", "[[d]]", PriorityHigh, now, nil)
	if a := NextStep(c); a.ToStatus != StatusGrooming || a.Blocked {
		t.Errorf("backlog next = %+v", a)
	}

	// Grooming without scope doc -> blocked.
	c.Status = StatusGrooming
	c.Criteria = groomed
	if a := NextStep(c); !a.Blocked {
		t.Error("grooming without scope doc must be blocked")
	}
	c.ScopeDoc = "12-Scope-Docs/x.md"
	if a := NextStep(c); a.Intent != "grooming-validate" || a.Tool != "kanban.grooming-validate" || a.Blocked {
		t.Errorf("groomed next = %+v", a)
	}

	// Ready without sprint/agent -> blocked.
	c.Status = StatusReady
	if a := NextStep(c); !a.Blocked {
		t.Error("ready without sprint/agent must be blocked")
	}
	c.SprintID, c.Agent = "SP-1", "orchestrator"
	if a := NextStep(c); a.ToStatus != StatusDoing || a.Blocked {
		t.Errorf("ready next = %+v", a)
	}

	// Tested without criteria met -> blocked.
	c.Status = StatusTested
	if a := NextStep(c); !a.Blocked {
		t.Error("tested with unmet criteria must be blocked")
	}
	for i := range c.Criteria {
		c.Criteria[i].Met = true
	}
	if a := NextStep(c); a.ToStatus != StatusDone || a.Blocked {
		t.Errorf("tested next = %+v", a)
	}
}

func TestNewCardValidation(t *testing.T) {
	now := time.Unix(0, 0)
	if _, err := NewCard("", "", "t", "", PriorityHigh, now, nil); err != ErrEmptyCardID {
		t.Errorf("want ErrEmptyCardID, got %v", err)
	}
	if _, err := NewCard("CD-1", "", "", "", PriorityHigh, now, nil); err != ErrEmptyTitle {
		t.Errorf("want ErrEmptyTitle, got %v", err)
	}
	if _, err := NewCard("CD-1", "", "t", "", "bogus", now, nil); err != ErrInvalidPriority {
		t.Errorf("want ErrInvalidPriority, got %v", err)
	}
}

func TestNextStep_MethodologyHint(t *testing.T) {
	simple := Card{ID: "C-1", Title: "Update button color", Status: StatusDoing}
	act := NextStep(simple)
	if act.MethodologyHint == "" || !strings.Contains(act.MethodologyHint, "workspace_kb-search") {
		t.Fatalf("expected KB/tip methodology hint, got %q", act.MethodologyHint)
	}
	if strings.Contains(act.MethodologyHint, "Spock") {
		t.Fatalf("did not expect Spock hint on simple UI card, got %q", act.MethodologyHint)
	}

	algo := Card{ID: "C-2", Title: "Design retry FSM and lock protocol", Status: StatusGrooming}
	actAlgo := NextStep(algo)
	if !strings.Contains(actAlgo.MethodologyHint, "Spock") || !strings.Contains(actAlgo.MethodologyHint, "formal-spec") {
		t.Fatalf("expected Spock formal-spec hint on algorithmic card, got %q", actAlgo.MethodologyHint)
	}

	done := Card{ID: "C-3", Title: "Algorithm done", Status: StatusDone}
	if got := NextStep(done).MethodologyHint; got != "" {
		t.Fatalf("expected empty methodology hint on terminal card, got %q", got)
	}
}
