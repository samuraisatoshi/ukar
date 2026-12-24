package kanban_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

const (
	orderNoTitle = "The card has no title: give it a title that says the conclusion first."
	orderNoRef   = "The card has no ref to the vault doc: link a path that ends in .md with kanban_card-scope-doc."
	orderPlain   = "The description holds acceptance criteria as plain text: move them to the criteria list."
)

// sufficientCard is a card that has everything: a title, a description of 40 characters, a ref and 2 criteria.
func sufficientCard() kanban.Card {
	return kanban.Card{
		Title:       "A card that says what it is about",
		Description: strings.Repeat("a", 40),
		ScopeDoc:    "12-Scope-Docs/CD-1-title.md",
		Criteria:    []kanban.Criterion{{Description: "first"}, {Description: "second"}},
	}
}

func TestPlainTextCriteriaOrder_EachFixedPattern(t *testing.T) {
	t.Parallel()
	yes := map[string]string{
		"english heading":                   "Problem.\nAcceptance criteria\n- one",
		"english heading with colon":        "Problem.\nAcceptance criteria:\n- one",
		"english heading with text":         "Acceptance criteria: the system does X.",
		"markdown heading":                  "Text.\n## Acceptance criteria\nsomething",
		"markdown heading with colon":       "### Acceptance Criteria:\n",
		"bold heading":                      "Text.\n**Acceptance criteria**\n",
		"bold heading with colon":           "**Acceptance criteria:** the list",
		"upper case":                        "ACCEPTANCE CRITERIA\n",
		"portuguese heading":                "Critérios de aceite\n- um",
		"portuguese heading without accent": "Criterios de aceite:\n- um",
		"portuguese singular":               "Critério de aceite:\n",
		"portuguese acceptance":             "## Critérios de aceitação\n",
		"checkbox open":                     "Text.\n- [ ] the system does X\n",
		"checkbox done":                     "Text.\n- [x] the system does X\n",
		"checkbox big X with star":          "* [X] done\n",
		"checkbox with plus":                "+ [ ] item\n",
		"AC and a number":                   "Text.\nAC1: the system does X\n",
		"AC space number":                   "AC 2 the system does X\n",
		"AC dash number":                    "AC-3: the system does X\n",
		"AC in a bullet":                    "- AC4: the system does X\n",
		"indented checkbox":                 "Text.\n   - [ ] indented\n",
	}
	for name, text := range yes {
		got, found := kanban.PlainTextCriteriaOrder(text)
		if !found || got != orderPlain {
			t.Errorf("%s: found=%v order=%q, want the order", name, found, got)
		}
	}
	no := map[string]string{
		"empty":                                  "",
		"prose that names the words":             "The acceptance criteria are in the list.",
		"prose with criteria inside a sentence":  "We keep acceptance criteria out of this text.",
		"a heading with other words":             "## Acceptance criteria review of the vendor",
		"a link in a list":                       "- [the guide](docs/guide.md) explains it",
		"a list with no checkbox":                "- one\n- two\n",
		"a bracket that is not a checkbox":       "- [see note] one",
		"AC inside a word":                       "The pacing 3 is fine.\nDACA1 is a code",
		"lower case ac and a number":             "ac1 is not a pattern",
		"AC with no number":                      "AC is the abbreviation of air conditioning",
		"AC in the middle of a line":             "See the file and AC1 later.",
		"a checkbox in the middle of a sentence": "Use the syntax - [ ] to make a task.",
		"critério alone in a sentence":           "O critério de aceite fica na lista.",
	}
	for name, text := range no {
		if got, found := kanban.PlainTextCriteriaOrder(text); found {
			t.Errorf("%s: found a pattern in %q (order %q), want none", name, text, got)
		}
	}
}

func TestPlainTextCriteriaOrder_TheOrderIsOneShortSentence(t *testing.T) {
	t.Parallel()
	got, _ := kanban.PlainTextCriteriaOrder("AC1: x")
	if n := len(strings.Fields(got)); n > 20 {
		t.Fatalf("the order has %d words, want at most 20", n)
	}
	if strings.Count(got, ". ") > 0 || !strings.HasSuffix(got, ".") {
		t.Fatalf("the order is not one sentence: %q", got)
	}
}

func TestSufficiencyOrders_TruthTable(t *testing.T) {
	t.Parallel()
	base := sufficientCard()
	if got := kanban.SufficiencyOrders(base); len(got) != 0 {
		t.Fatalf("a sufficient card got orders: %q", got)
	}
	if !base.IsSufficient() || kanban.CheckCardSufficient(base) != nil {
		t.Fatal("a sufficient card is not sufficient")
	}
	cases := []struct {
		name   string
		mutate func(*kanban.Card)
		want   []string // the start of each order
	}{
		{"no title", func(c *kanban.Card) { c.Title = "" }, []string{orderNoTitle}},
		{"a title of spaces", func(c *kanban.Card) { c.Title = "   " }, []string{orderNoTitle}},
		{"no description", func(c *kanban.Card) { c.Description = "" }, []string{"The description is too short (0 of 40 characters): say what the card is about."}},
		{"a description of 39", func(c *kanban.Card) { c.Description = strings.Repeat("a", 39) }, []string{"The description is too short (39 of 40 characters): say what the card is about."}},
		{"a description of 40 spaces and a letter", func(c *kanban.Card) { c.Description = strings.Repeat(" ", 40) + "a" }, []string{"The description is too short (1 of 40 characters): say what the card is about."}},
		{"no ref", func(c *kanban.Card) { c.ScopeDoc = "" }, []string{orderNoRef}},
		{"a ref of spaces", func(c *kanban.Card) { c.ScopeDoc = "  " }, []string{orderNoRef}},
		{"a ref that is not an md path", func(c *kanban.Card) { c.ScopeDoc = "12-Scope-Docs/CD-1-title" }, []string{orderNoRef}},
		{"a ref in upper case", func(c *kanban.Card) { c.ScopeDoc = "DOC.MD" }, nil},
		{"one criterion", func(c *kanban.Card) { c.Criteria = c.Criteria[:1] }, []string{"The criteria list is too short (1 of 2): add them with kanban_card-criteria-add."}},
		{"no criteria", func(c *kanban.Card) { c.Criteria = nil }, []string{"The criteria list is too short (0 of 2): add them with kanban_card-criteria-add."}},
		{"plain text criteria", func(c *kanban.Card) { c.Description = strings.Repeat("a", 40) + "\nAcceptance criteria:\n- one" }, []string{orderPlain}},
		{"everything missing", func(c *kanban.Card) { *c = kanban.Card{} }, []string{orderNoTitle, "The description is too short (0", orderNoRef, "The criteria list is too short (0"}},
	}
	for _, tc := range cases {
		c := sufficientCard()
		tc.mutate(&c)
		got := kanban.SufficiencyOrders(c)
		want := tc.want
		if len(got) != len(want) {
			t.Errorf("%s: %d orders %q, want %d", tc.name, len(got), got, len(want))
			continue
		}
		for i := range want {
			if !strings.HasPrefix(got[i], want[i]) {
				t.Errorf("%s: order %d = %q, want it to start with %q", tc.name, i, got[i], want[i])
			}
		}
		if (len(got) == 0) != c.IsSufficient() {
			t.Errorf("%s: IsSufficient disagrees with the orders", tc.name)
		}
	}
}

func TestSufficiencyOrders_TheDescriptionIsCountedInRunesAndTheOrdersAreShort(t *testing.T) {
	t.Parallel()
	for _, r := range []string{"é", "界", "😀"} {
		c := sufficientCard()
		c.Description = strings.Repeat(r, 40)
		if got := kanban.SufficiencyOrders(c); len(got) != 0 {
			t.Errorf("40 runes of %q (%d bytes each): %q, want none", r, len(r), got)
		}
		c.Description = strings.Repeat(r, 39)
		if got := kanban.SufficiencyOrders(c); len(got) != 1 {
			t.Errorf("39 runes of %q: %q, want one order", r, got)
		}
	}
	for _, o := range kanban.SufficiencyOrders(kanban.Card{Description: "x\nAC1: y"}) {
		if n := len(strings.Fields(o)); n > 20 {
			t.Errorf("an order has %d words, want at most 20: %q", n, o)
		}
	}
}

func TestSufficiencyOrders_TheOrdersComeInTheFixedOrder(t *testing.T) {
	t.Parallel()
	c := kanban.Card{Description: "AC1: only this", Criteria: nil}
	got := kanban.SufficiencyOrders(c)
	wantStarts := []string{"The card has no title", "The description is too short (14", "The card has no ref", "The criteria list is too short (0", "The description holds acceptance criteria"}
	if len(got) != len(wantStarts) {
		t.Fatalf("orders = %q", got)
	}
	for i, w := range wantStarts {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("order %d = %q, want it to start with %q", i, got[i], w)
		}
	}
}

func TestCheckCardSufficient_ReturnsTheErrorWithTheOrders(t *testing.T) {
	t.Parallel()
	c := sufficientCard()
	c.ScopeDoc = ""
	err := kanban.CheckCardSufficient(c)
	if !errors.Is(err, kanban.ErrCardInsufficient) {
		t.Fatalf("errors.Is(err, ErrCardInsufficient) = false for %v", err)
	}
	var se *kanban.CardSufficiencyError
	if !errors.As(err, &se) || len(se.Orders) != 1 || se.Orders[0] != orderNoRef {
		t.Fatalf("errors.As gave %+v", se)
	}
	if !strings.Contains(err.Error(), orderNoRef) {
		t.Fatalf("the message does not hold the order: %q", err.Error())
	}
}

// The old rule of IsGroomed (v1) does not change: a description of 280 characters replaces the ref.
func TestIsGroomed_UnderV1StillAcceptsADescriptionOf280CharactersWithNoRef(t *testing.T) {
	t.Parallel()
	c := kanban.Card{Description: strings.Repeat("a", 280), Criteria: []kanban.Criterion{{Description: "a"}, {Description: "b"}}}
	if !c.IsGroomed() {
		t.Fatal("IsGroomed changed: a card of 280 characters and no ref is groomed under v1")
	}
	if c.IsSufficient() {
		t.Fatal("under v2 the same card is not sufficient: it has no ref")
	}
}

// WriteOrders gives the plain-text order when a write changes the description, and only then.
func TestWriteOrders_APlainTextDescriptionIsRefusedWhenItIsWritten(t *testing.T) {
	t.Parallel()
	plain := "Text.\nAcceptance criteria:\n- one"
	got := kanban.WriteOrders(kanban.Card{}, kanban.Card{Description: plain})
	if len(got) != 1 || got[0] != orderPlain {
		t.Fatalf("a new card with a plain-text description: %q", got)
	}
	// An update that changes the description to another plain text is refused.
	if got := kanban.WriteOrders(kanban.Card{Description: plain}, kanban.Card{Description: plain + "\n- two"}); len(got) != 1 {
		t.Fatalf("a changed plain-text description: %q", got)
	}
	// The same text sent again, or a write that does not change the description, passes: the old card is not blocked.
	if got := kanban.WriteOrders(kanban.Card{Description: plain}, kanban.Card{Description: plain, Title: "new"}); len(got) != 0 {
		t.Fatalf("an unchanged description got orders: %q", got)
	}
	// A fix passes.
	if got := kanban.WriteOrders(kanban.Card{Description: plain}, kanban.Card{Description: "A clean description."}); len(got) != 0 {
		t.Fatalf("a fix was refused: %q", got)
	}
	// A long plain-text description gets both orders, the length first.
	long := plain + strings.Repeat("x", 1100)
	if got := kanban.WriteOrders(kanban.Card{}, kanban.Card{Description: long}); len(got) != 2 || !strings.HasPrefix(got[0], "Description is") || got[1] != orderPlain {
		t.Fatalf("a long plain-text description: %q", got)
	}
}
