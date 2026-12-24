package kanban_test

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// wantRule is the text that the groom steps and the agent rules teach (CD-GROOMING-CARD-SHAPE-ORDERS,
// CD-GROOMING-DET-BRIEF-ORDERS).
const wantRule = "Keep the card description within 1,000 characters, each criterion within 400, with at most 6 criteria and 4 cardtasks. Put the spec in a vault doc. A bigger spec is an epic: split it."

func TestCardShapeRule_NamesTheLimitsInThreeShortSentences(t *testing.T) {
	t.Parallel()
	if got := kanban.CardShapeRule(); got != wantRule {
		t.Fatalf("rule = %q, want %q", got, wantRule)
	}
	sentences := strings.SplitAfter(wantRule, ". ")
	if len(sentences) != 3 {
		t.Fatalf("the rule has %d sentences, want 3", len(sentences))
	}
	for _, s := range sentences {
		if n := len(strings.Fields(s)); n > 20 {
			t.Errorf("sentence has %d words, want at most 20: %q", n, s)
		}
	}
}

// TestNextStep_KeepsThePreviousTextOfTheGroomSteps: the domain steps never carry the rule. A workspace on card
// policy v1 gets these texts. Only a workspace on v2 gets the rule, added by WithCardShapeRule.
func TestNextStep_KeepsThePreviousTextOfTheGroomSteps(t *testing.T) {
	t.Parallel()
	c, err := kanban.NewCard("CD-1", "", "t", "[[d]]", kanban.PriorityHigh, time.Unix(0, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := kanban.NextStep(c).Description, "Move to grooming to define spec and acceptance criteria."; got != want {
		t.Errorf("backlog step = %q, want %q", got, want)
	}
	c.Status = kanban.StatusGrooming
	if got, want := kanban.NextStep(c).Description, "Link a scope doc and add at least 2 acceptance criteria before readying."; got != want {
		t.Errorf("grooming step without criteria = %q, want %q", got, want)
	}
	c.Criteria = []kanban.Criterion{{Description: "a"}, {Description: "b"}}
	c.ScopeDoc = "12-Scope-Docs/x.md"
	if got, want := kanban.NextStep(c).Description, "Run grooming-validate to classify complexity and check AC quality."; got != want {
		t.Errorf("groomed step = %q, want %q", got, want)
	}
	// Even a step that has a rule added later has none in the pure function.
	c.SprintID, c.Agent = "SP-1", "orchestrator"
	for _, st := range []kanban.CardStatus{kanban.StatusBacklog, kanban.StatusGrooming, kanban.StatusReady, kanban.StatusDoing, kanban.StatusReview, kanban.StatusTested, kanban.StatusDone} {
		c.Status = st
		if a := kanban.NextStep(c); strings.Contains(a.Description, kanban.CardShapeRule()) {
			t.Errorf("the pure step for %s carries the card shape rule: %+v", st, a)
		}
	}
}

func TestAction_WithCardShapeRuleAddsTheRuleToTheGroomStepsOnly(t *testing.T) {
	t.Parallel()
	c, err := kanban.NewCard("CD-1", "", "t", "[[d]]", kanban.PriorityHigh, time.Unix(0, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	has := func(a kanban.Action) bool { return strings.Contains(a.Description, kanban.CardShapeRule()) }

	base := kanban.NextStep(c)
	if a := base.WithCardShapeRule(); !has(a) || a.Intent != "groom" || a.Blocked || a.Description != base.Description+" "+kanban.CardShapeRule() {
		t.Errorf("backlog step = %+v, want the groom step with the rule at the end", a)
	}
	c.Status = kanban.StatusGrooming
	if a := kanban.NextStep(c).WithCardShapeRule(); !has(a) || !a.Blocked {
		t.Errorf("grooming step without criteria = %+v, want a blocked step with the rule", a)
	}
	c.Criteria = []kanban.Criterion{{Description: "a"}, {Description: "b"}}
	c.ScopeDoc = "12-Scope-Docs/x.md"
	if a := kanban.NextStep(c).WithCardShapeRule(); !has(a) || a.Intent != "grooming-validate" || a.Tool != "kanban.grooming-validate" {
		t.Errorf("groomed step = %+v, want the grooming-validate step with the rule", a)
	}
	// The other steps do not carry the rule: it is about writing the card, not about the work.
	// A sprint and an agent make the ready step the one with its pre-conditions met.
	c.SprintID, c.Agent = "SP-1", "orchestrator"
	for _, st := range []kanban.CardStatus{kanban.StatusReady, kanban.StatusDoing, kanban.StatusReview, kanban.StatusBlocked, kanban.StatusTested, kanban.StatusDone, kanban.StatusDiscarded} {
		c.Status = st
		a := kanban.NextStep(c)
		if got := a.WithCardShapeRule(); !reflect.DeepEqual(got, a) {
			t.Errorf("the step for %s changed: %+v, want %+v", st, got, a)
		}
	}
	// The steps that the gates give are not groom steps either.
	for _, a := range []kanban.Action{{Intent: "resolve-gates", Description: "Grooming gate pending: x"}, {Intent: "ready", Description: "Grooming gates resolved"}} {
		if a.TeachesCardShape() || !reflect.DeepEqual(a.WithCardShapeRule(), a) {
			t.Errorf("the %s step must not carry the rule", a.Intent)
		}
	}
}

func TestCardShapeRule_IsInTheAgentRulesAndInTheGeneratedDoc(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		"../../../docs/agent-rules/kanban-lifecycle.md",
		"../../../ukar-mcp/src/resources/agents-doc.ts", // generated: run node scripts/gen-agents-doc.ts in ukar-mcp after a change
	} {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !strings.Contains(string(raw), wantRule) {
			t.Errorf("%s does not contain the card shape rule", p)
		}
	}
}
