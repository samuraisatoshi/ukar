package kanban_test

// CD-GROOMING-DET-STE-CHECK, task T03: the write guard adds the STE orders for the text that a write changes. The
// orders come from the same function as grooming-validate, and text that a write leaves as it was is not checked.

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// words(n) comes from card_ste_test.go: one sentence of n words that ends with a full stop.

func hasPrefixAt(t *testing.T, orders []string, i int, prefix string) {
	t.Helper()
	if i >= len(orders) || !strings.HasPrefix(orders[i], prefix) {
		t.Fatalf("orders %q: item %d does not start with %q", orders, i, prefix)
	}
}

func TestWriteOrders_STE_ADescriptionThatChangesIsChecked(t *testing.T) {
	t.Parallel()
	got := kanban.WriteOrders(cardOf("old"), cardOf(words(26)))
	want := []string{`Description: Shorten the sentence that starts with "word word word word word". It has 26 words and the limit is 25.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orders = %q, want %q", got, want)
	}
	if got := kanban.WriteOrders(cardOf("old"), cardOf(words(25))); len(got) != 0 {
		t.Fatalf("a description at the limit of 25 words got orders: %q", got)
	}
}

func TestWriteOrders_STE_ACriterionThatIsNewOrChangedIsChecked(t *testing.T) {
	t.Parallel()
	want := []string{`Criterion 2: Shorten the sentence that starts with "word word word word word". It has 21 words and the limit is 20.`}
	for name, c := range map[string][2]kanban.Card{
		"new":     {cardOf("d", "ok"), cardOf("d", "ok", words(21))},
		"changed": {cardOf("d", "ok", "fine"), cardOf("d", "ok", words(21))},
	} {
		if got := kanban.WriteOrders(c[0], c[1]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: orders = %q, want %q", name, got, want)
		}
	}
	if got := kanban.WriteOrders(cardOf("d", "ok"), cardOf("d", "ok", words(20))); len(got) != 0 {
		t.Fatalf("a criterion at the limit of 20 words got orders: %q", got)
	}
}

func TestWriteOrders_STE_TextThatTheWriteLeavesAsItWasIsNotChecked(t *testing.T) {
	t.Parallel()
	old := cardOf(words(40), "ok", words(30))
	for name, after := range map[string]kanban.Card{
		"same card":                   cardOf(words(40), "ok", words(30)),
		"a good criterion is added":   cardOf(words(40), "ok", words(30), "A new criterion."),
		"a criterion is removed":      cardOf(words(40), words(30)), // the old text moves up and keeps its words
		"the first criterion changes": cardOf(words(40), "fine", words(30)),
		"the order of criteria":       cardOf(words(40), words(30), "ok"),
	} {
		if got := kanban.WriteOrders(old, after); len(got) != 0 {
			t.Errorf("%s: old text was checked again: %q", name, got)
		}
	}
}

func TestWriteOrders_STE_ASecondCopyOfAnOldCriterionIsNewText(t *testing.T) {
	t.Parallel()
	got := kanban.WriteOrders(cardOf("d", "ok", words(30)), cardOf("d", "ok", words(30), words(30)))
	want := []string{`Criterion 3: Shorten the sentence that starts with "word word word word word". It has 30 words and the limit is 20.`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orders = %q, want %q", got, want)
	}
}

func TestWriteOrders_STE_TwoOldCopiesOfACriterionStayUnchecked(t *testing.T) {
	t.Parallel()
	old := cardOf("d", "ok", words(30), words(30))
	if got := kanban.WriteOrders(old, cardOf("d", "ok", words(30), words(30))); len(got) != 0 {
		t.Fatalf("two old copies were checked again: %q", got)
	}
	got := kanban.WriteOrders(old, cardOf("d", "ok", words(30), words(30), words(30)))
	if len(got) != 1 || !strings.HasPrefix(got[0], "Criterion 4: Shorten the sentence") {
		t.Fatalf("the third copy must get one order for criterion 4, got %q", got)
	}
}

func TestWriteOrders_STE_AWriteOfThePortugueseTextGetsAnOrderForEachText(t *testing.T) {
	t.Parallel()
	got := kanban.WriteOrders(cardOf("old"), cardOf("Isto não funciona.", "Critério aprovado."))
	want := []string{
		`Description: Write the sentence that starts with "Isto não funciona" in English.`,
		`Criterion 1: Write the sentence that starts with "Critério aprovado" in English.`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orders = %q, want %q", got, want)
	}
}

func TestWriteOrders_STE_TheSteOrdersComeAfterTheShapeOrders(t *testing.T) {
	t.Parallel()
	after := cardOf(rep("a", 1001), append(criteriaOf(6, "ok"), words(21))...)
	got := kanban.WriteOrders(kanban.Card{}, after)
	if len(got) != 3 {
		t.Fatalf("orders = %q, want 3", got)
	}
	hasPrefixAt(t, got, 0, "Description is 1,001")
	hasPrefixAt(t, got, 1, "Criteria are 7")
	hasPrefixAt(t, got, 2, "Criterion 7: Shorten the sentence")
}

func TestWriteOrders_STE_SameOrdersAsTheCheckOfAWholeCard(t *testing.T) {
	t.Parallel()
	c := cardOf(words(30)+"\n\nIsto não funciona.", words(21), "Ok.")
	got := kanban.WriteOrders(kanban.Card{}, c)
	want := kanban.ReviewCardSTE(c).Orders
	if len(want) != 3 || !reflect.DeepEqual(got, want) {
		t.Fatalf("WriteOrders = %q, ReviewCardSTE = %q: the texts must come from one place", got, want)
	}
}

func TestWriteOrders_STE_ThePassiveVoiceNoteNeverBlocksAWrite(t *testing.T) {
	t.Parallel()
	c := cardOf("The report was written by the agent.")
	if r := kanban.ReviewWriteSTE(kanban.Card{}, c); len(r.Notes) == 0 {
		t.Fatal("the test text must give a passive voice note")
	}
	if got := kanban.WriteOrders(kanban.Card{}, c); len(got) != 0 {
		t.Fatalf("a passive voice note blocked the write: %q", got)
	}
}

func TestCheckCardWrite_STE_RefusesWithTheSteOrders(t *testing.T) {
	t.Parallel()
	err := kanban.CheckCardWrite(cardOf("old"), cardOf("Isto não funciona."))
	var cse *kanban.CardShapeError
	if !errors.Is(err, kanban.ErrCardShape) || !errors.As(err, &cse) {
		t.Fatalf("error = %v, want a CardShapeError", err)
	}
	if want := []string{`Description: Write the sentence that starts with "Isto não funciona" in English.`}; !reflect.DeepEqual(cse.Orders, want) {
		t.Fatalf("orders = %q, want %q", cse.Orders, want)
	}
	if err := kanban.CheckCardWrite(cardOf("old"), cardOf("The text is plain.", "Run the test.")); err != nil {
		t.Fatalf("a card in plain English was refused: %v", err)
	}
}
