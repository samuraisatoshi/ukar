package kanban_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func cardOf(description string, criteria ...string) kanban.Card {
	c := kanban.Card{Title: "t", Description: description}
	for _, d := range criteria {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: d})
	}
	return c
}

func rep(s string, n int) string { return strings.Repeat(s, n) }

func criteriaOf(n int, text string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = text
	}
	return out
}

const (
	descOrderFor1001 = "Description is 1,001 characters, over the limit of 1,000: move the spec to a vault doc and link it."
	critOrderFor401  = "shorten it, and move the detail to the vault doc."
)

func TestWriteOrders_ANewCardGivesTheSameOrdersAsTheShapeCheck(t *testing.T) {
	t.Parallel()
	cases := []kanban.Card{
		cardOf("short"),
		cardOf(rep("a", 1000), criteriaOf(6, rep("b", 400))...),
		cardOf(rep("a", 1001)),
		cardOf("short", rep("b", 401)),
		cardOf("short", criteriaOf(7, "ok")...),
		cardOf(rep("a", 5000), append(criteriaOf(6, "ok"), rep("c", 900))...),
		cardOf(rep("ü", 1001), rep("ü", 401)), // two bytes; "ü" is not a Portuguese letter, so only the limits fire
	}
	for i, c := range cases {
		want := kanban.EvaluateCardShape(c, 0).Orders
		got := kanban.WriteOrders(kanban.Card{}, c)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("case %d: WriteOrders = %q, EvaluateCardShape = %q: the texts must come from one place", i, got, want)
		}
	}
}

func TestWriteOrders_DescriptionUnderAtOver(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		n    int
		want int
	}{{999, 0}, {1000, 0}, {1001, 1}} {
		got := kanban.WriteOrders(cardOf("old"), cardOf(rep("a", tc.n)))
		if len(got) != tc.want {
			t.Errorf("description of %d: %d orders (%q), want %d", tc.n, len(got), got, tc.want)
		}
	}
	if got := kanban.WriteOrders(cardOf("old"), cardOf(rep("a", 1001))); len(got) != 1 || got[0] != descOrderFor1001 {
		t.Errorf("order = %q, want %q", got, descOrderFor1001)
	}
}

func TestWriteOrders_CriterionUnderAtOverWithItsNumber(t *testing.T) {
	t.Parallel()
	before := cardOf("d", criteriaOf(3, "ok")...)
	for _, tc := range []struct {
		n    int
		want int
	}{{399, 0}, {400, 0}, {401, 1}} {
		after := cardOf("d", append(criteriaOf(3, "ok"), rep("b", tc.n))...)
		got := kanban.WriteOrders(before, after)
		if len(got) != tc.want {
			t.Errorf("criterion of %d: %d orders (%q), want %d", tc.n, len(got), got, tc.want)
		}
	}
	got := kanban.WriteOrders(before, cardOf("d", append(criteriaOf(3, "ok"), rep("b", 401))...))
	if len(got) != 1 || !strings.HasPrefix(got[0], "Criterion 4 is 401 characters, over the limit of 400: ") || !strings.HasSuffix(got[0], critOrderFor401) {
		t.Errorf("order = %q, want the order for criterion 4", got)
	}
}

func TestWriteOrders_CountOfCriteriaAfterTheWrite(t *testing.T) {
	t.Parallel()
	six := cardOf("d", criteriaOf(6, "ok")...)
	// A short seventh criterion breaks the count.
	got := kanban.WriteOrders(six, cardOf("d", criteriaOf(7, "ok")...))
	if len(got) != 1 || !strings.HasPrefix(got[0], "Criteria are 7, over the limit of 6: ") {
		t.Fatalf("adding a 7th criterion: %q", got)
	}
	// A card that already has 7 criteria: another one is refused, because the count after the write is 8.
	seven := cardOf("d", criteriaOf(7, "ok")...)
	if got := kanban.WriteOrders(seven, cardOf("d", criteriaOf(8, "ok")...)); len(got) != 1 || !strings.HasPrefix(got[0], "Criteria are 8") {
		t.Fatalf("adding to a card that is already over the count: %q", got)
	}
	// A write that adds no criterion leaves the card as it is: no order for the count.
	if got := kanban.WriteOrders(seven, cardOf("new description", criteriaOf(7, "ok")...)); len(got) != 0 {
		t.Fatalf("a card already over the count was changed by a description write: %q", got)
	}
	// A write that removes a criterion passes.
	if got := kanban.WriteOrders(seven, cardOf("d", criteriaOf(6, "ok")...)); len(got) != 0 {
		t.Fatalf("removing a criterion was refused: %q", got)
	}
}

func TestWriteOrders_TextThatTheWriteLeavesAsItWasGetsNoOrder(t *testing.T) {
	t.Parallel()
	legacy := cardOf(rep("a", 10000), rep("b", 900), "ok")
	// A write of the title or of the priority does not change the text.
	same := legacy
	same.Title = "another title"
	if got := kanban.WriteOrders(legacy, same); len(got) != 0 {
		t.Fatalf("a write that changes no text got orders: %q", got)
	}
	// A write that sends the same long description again changes nothing, so it gets no order either.
	if got := kanban.WriteOrders(legacy, cardOf(rep("a", 10000), rep("b", 900), "ok")); len(got) != 0 {
		t.Fatalf("the same long text sent again got orders: %q", got)
	}
	// A write that changes the long description to another long one is refused.
	if got := kanban.WriteOrders(legacy, cardOf(rep("x", 10000), rep("b", 900), "ok")); len(got) != 1 {
		t.Fatalf("a new long description: %q, want one order", got)
	}
	// A write that fixes the long description passes, even if a criterion is still long.
	if got := kanban.WriteOrders(legacy, cardOf("short", rep("b", 900), "ok")); len(got) != 0 {
		t.Fatalf("fixing the description was refused because of an old long criterion: %q", got)
	}
	// A criterion that is edited to another long text is refused.
	if got := kanban.WriteOrders(legacy, cardOf(rep("a", 10000), rep("z", 900), "ok")); len(got) != 1 || !strings.HasPrefix(got[0], "Criterion 1 is 900") {
		t.Fatalf("an edited long criterion: %q", got)
	}
}

func TestWriteOrders_SeveralOrdersComeInTheFixedOrder(t *testing.T) {
	t.Parallel()
	after := cardOf(rep("a", 2000), append(criteriaOf(6, "ok"), rep("c", 500))...)
	got := kanban.WriteOrders(kanban.Card{}, after)
	if len(got) != 3 || !strings.HasPrefix(got[0], "Description is") || !strings.HasPrefix(got[1], "Criterion 7 is") || !strings.HasPrefix(got[2], "Criteria are 7") {
		t.Fatalf("orders = %q, want the description, the criterion and the count, in this order", got)
	}
}

func TestWriteOrders_CountsRunesNotBytes(t *testing.T) {
	t.Parallel()
	// 1,000 runes of 2 bytes and of 4 bytes are at the limit. 1,001 are over it.
	for _, r := range []string{"ü", "😀", "界"} {
		if got := kanban.WriteOrders(kanban.Card{}, cardOf(rep(r, 1000), rep(r, 400))); len(got) != 0 {
			t.Errorf("1,000 runes of %q (%d bytes each): %q, want none", r, len(r), got)
		}
		if got := kanban.WriteOrders(kanban.Card{}, cardOf(rep(r, 1001), rep(r, 401))); len(got) != 2 {
			t.Errorf("1,001 runes of %q: %q, want two orders", r, got)
		}
	}
}

func TestCheckCardWrite_ReturnsTheErrorWithTheOrders(t *testing.T) {
	t.Parallel()
	if err := kanban.CheckCardWrite(kanban.Card{}, cardOf("short", "ok")); err != nil {
		t.Fatalf("a card within the limits was refused: %v", err)
	}
	err := kanban.CheckCardWrite(kanban.Card{}, cardOf(rep("a", 1001)))
	if err == nil {
		t.Fatal("want an error")
	}
	if !errors.Is(err, kanban.ErrCardShape) {
		t.Fatalf("errors.Is(err, ErrCardShape) = false for %v", err)
	}
	var cse *kanban.CardShapeError
	if !errors.As(err, &cse) || len(cse.Orders) != 1 || cse.Orders[0] != descOrderFor1001 {
		t.Fatalf("errors.As gave %+v", cse)
	}
	if !strings.Contains(err.Error(), descOrderFor1001) {
		t.Fatalf("the message does not hold the order: %q", err.Error())
	}
}

func TestWriteOrders_IsPureAndDoesNotChangeTheCards(t *testing.T) {
	t.Parallel()
	before, after := cardOf("old", "a"), cardOf(rep("a", 1500), "a", rep("b", 500))
	b0, a0 := cardOf("old", "a"), cardOf(rep("a", 1500), "a", rep("b", 500))
	first := kanban.WriteOrders(before, after)
	for i := 0; i < 20; i++ {
		if got := kanban.WriteOrders(before, after); !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d gave %q, the first gave %q", i, got, first)
		}
	}
	if !reflect.DeepEqual(before, b0) || !reflect.DeepEqual(after, a0) {
		t.Fatal("WriteOrders changed a card")
	}
}
