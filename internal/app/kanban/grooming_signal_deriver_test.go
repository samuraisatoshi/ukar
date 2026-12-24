package kbapp_test

import (
	"testing"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func completeContract() cardtaskdomain.TaskContract {
	return cardtaskdomain.TaskContract{
		CardID:         "CD-X",
		CardSummary:    "do the thing",
		Unit:           cardtaskdomain.Unit{Type: cardtaskdomain.UnitClass, Name: "domain/x.Thing"},
		Postconditions: []string{"thing exists"},
	}
}

func TestDeriveGroomingSignalInput_ScopeDocAndCriteria(t *testing.T) {
	t.Parallel()
	card := kanban.Card{ScopeDoc: "12-Scope-Docs/x.md", Criteria: []kanban.Criterion{{Description: "a"}, {Description: "b"}}}
	in := kbapp.DeriveGroomingSignalInput(card, nil)
	if !in.HasScopeDoc {
		t.Error("HasScopeDoc = false, want true")
	}
	if in.CriteriaCount != 2 {
		t.Errorf("CriteriaCount = %d, want 2", in.CriteriaCount)
	}
	if in.TaskContractComplete {
		t.Error("TaskContractComplete = true with no tasks, want false")
	}
}

func TestDeriveGroomingSignalInput_TaskContractComplete(t *testing.T) {
	t.Parallel()
	card := kanban.Card{ScopeDoc: "x.md"}
	// incomplete: missing postcondition
	incomplete := completeContract()
	incomplete.Postconditions = nil
	tasks := []cardtaskdomain.CardTask{{Contract: incomplete}}
	if kbapp.DeriveGroomingSignalInput(card, tasks).TaskContractComplete {
		t.Error("TaskContractComplete = true for contract without postcondition, want false")
	}
	// complete
	tasks = []cardtaskdomain.CardTask{{Contract: completeContract()}}
	if !kbapp.DeriveGroomingSignalInput(card, tasks).TaskContractComplete {
		t.Error("TaskContractComplete = false for complete contract, want true")
	}
}

func TestDeriveGroomingSignalInput_InvariantCount(t *testing.T) {
	t.Parallel()
	card := kanban.Card{ScopeDoc: "x.md"}
	c := completeContract()
	c.InvariantsRef = []string{"INV-1", "INV-2"}
	c.Postconditions = []string{"thing exists", "auth token never logged"} // 1 security postcondition
	tasks := []cardtaskdomain.CardTask{{Contract: c}}
	got := kbapp.DeriveGroomingSignalInput(card, tasks).InvariantCount
	if got != 3 {
		t.Errorf("InvariantCount = %d, want 3 (2 refs + 1 security postcondition)", got)
	}
}

func TestDeriveGroomingSignalInput_Nondeterministic(t *testing.T) {
	t.Parallel()
	// deterministic CRUD card → false
	crud := kanban.Card{ScopeDoc: "x.md", Title: "add config field", Description: "simple CRUD update of a yaml key"}
	if kbapp.DeriveGroomingSignalInput(crud, nil).HasNondeterministicStateSpace {
		t.Error("HasNondeterministicStateSpace = true for CRUD card, want false")
	}
	// concurrency keyword in description → true
	conc := kanban.Card{ScopeDoc: "x.md", Title: "event bus", Description: "in-memory broker with consensus replication"}
	if !kbapp.DeriveGroomingSignalInput(conc, nil).HasNondeterministicStateSpace {
		t.Error("HasNondeterministicStateSpace = false for broker/consensus card, want true")
	}
}

// TestDeriveGroomingSignalInput_Deterministic asserts repeated derivation from
// the same inputs yields identical output (no LLM, no clock).
func TestDeriveGroomingSignalInput_Deterministic(t *testing.T) {
	t.Parallel()
	card := kanban.Card{ScopeDoc: "x.md", Title: "broker", Description: "distributed queue", Criteria: []kanban.Criterion{{Description: "a"}, {Description: "b"}}}
	tasks := []cardtaskdomain.CardTask{{Contract: completeContract()}}
	first := kbapp.DeriveGroomingSignalInput(card, tasks)
	for i := 0; i < 5; i++ {
		if kbapp.DeriveGroomingSignalInput(card, tasks) != first {
			t.Fatalf("run %d differs from first %+v", i, first)
		}
	}
}
