package kanban_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// shapeCard builds a card with a description of descRunes runes and n criteria of critRunes runes each.
func shapeCard(descRunes, n, critRunes int) kanban.Card {
	c := kanban.Card{Description: strings.Repeat("a", descRunes)}
	for i := 0; i < n; i++ {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: strings.Repeat("b", critRunes)})
	}
	return c
}

const (
	descOrder4001 = "Description is 1,001 characters, over the limit of 1,000: move the spec to a vault doc and link it."
	epicSuffix    = "split the card into an epic, one concern for each card."
)

func TestCardShapeLimitsArePinned(t *testing.T) {
	t.Parallel()
	// A change of a limit must be deliberate: it changes the rule that the orders and the next-step text teach.
	if kanban.CardDescriptionMaxChars != 1000 || kanban.CardCriterionMaxChars != 400 || kanban.CardMaxCriteria != 6 || kanban.CardMaxTasks != 4 {
		t.Fatalf("limits changed: %d description, %d criterion, %d criteria, %d tasks",
			kanban.CardDescriptionMaxChars, kanban.CardCriterionMaxChars, kanban.CardMaxCriteria, kanban.CardMaxTasks)
	}
}

func TestEvaluateCardShape_UnderAtOver(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		card      kanban.Card
		tasks     int
		wantSplit bool
		wantOrder string // the first order, or empty when there is none
	}{
		{"empty card", kanban.Card{}, 0, false, ""},
		{"description under", shapeCard(999, 0, 0), 0, false, ""},
		{"description at the limit", shapeCard(1000, 0, 0), 0, false, ""},
		{"description over by one", shapeCard(1001, 0, 0), 0, false, descOrder4001},
		{"criterion under", shapeCard(10, 1, 399), 0, false, ""},
		{"criterion at the limit", shapeCard(10, 1, 400), 0, false, ""},
		{"criterion over by one", shapeCard(10, 1, 401), 0, false, "Criterion 1 is 401 characters, over the limit of 400: shorten it, and move the detail to the vault doc."},
		{"criteria at the limit", shapeCard(10, 6, 1), 0, false, ""},
		{"criteria over by one", shapeCard(10, 7, 1), 0, true, "Criteria are 7, over the limit of 6: " + epicSuffix},
		{"tasks at the limit", shapeCard(10, 2, 1), 4, false, ""},
		{"tasks over by one", shapeCard(10, 2, 1), 5, true, "Cardtasks are 5, over the limit of 4: " + epicSuffix},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v := kanban.EvaluateCardShape(tc.card, tc.tasks)
			if v.SplitRequired != tc.wantSplit {
				t.Fatalf("split = %v, want %v (%v)", v.SplitRequired, tc.wantSplit, v.Orders)
			}
			if tc.wantOrder == "" {
				if v.HasOrders() || v.Orders != nil {
					t.Fatalf("orders = %q, want none", v.Orders)
				}
				return
			}
			if len(v.Orders) != 1 || v.Orders[0] != tc.wantOrder {
				t.Fatalf("orders = %q, want [%q]", v.Orders, tc.wantOrder)
			}
		})
	}
}

func TestEvaluateCardShape_TheSpecIsNotInTheCardSoNoCombinedLimit(t *testing.T) {
	t.Parallel()
	// A description at its limit and 6 criteria at theirs make 3,400 runes: no combined limit applies.
	v := kanban.EvaluateCardShape(shapeCard(1000, 6, 400), 4)
	if v.HasOrders() {
		t.Fatalf("a card at every limit got orders: %q", v.Orders)
	}
	if v.Shape.DescriptionChars != 1000 || v.Shape.LongestCriterionChars != 400 {
		t.Fatalf("shape = %+v", v.Shape)
	}
}

func TestEvaluateCardShape_CountsRunesNotBytes(t *testing.T) {
	t.Parallel()
	// "é" has 2 bytes and 1 rune: 1,000 of them are 2,000 bytes and still at the limit.
	if v := kanban.EvaluateCardShape(kanban.Card{Description: strings.Repeat("é", 1000)}, 0); v.HasOrders() || v.Shape.DescriptionChars != 1000 {
		t.Fatalf("1,000 runes: orders=%q chars=%d", v.Orders, v.Shape.DescriptionChars)
	}
	if v := kanban.EvaluateCardShape(kanban.Card{Description: strings.Repeat("é", 1001)}, 0); !v.HasOrders() || v.Shape.DescriptionChars != 1001 {
		t.Fatalf("1,001 runes: orders=%q chars=%d", v.Orders, v.Shape.DescriptionChars)
	}
	c := kanban.Card{Criteria: []kanban.Criterion{{Description: strings.Repeat("é", 400)}, {Description: strings.Repeat("\U0001F600", 401)}}}
	v := kanban.EvaluateCardShape(c, 0)
	if len(v.Orders) != 1 || !strings.HasPrefix(v.Orders[0], "Criterion 2 is 401 characters") || v.Shape.LongestCriterionChars != 401 {
		t.Fatalf("criteria in runes: orders=%q longest=%d", v.Orders, v.Shape.LongestCriterionChars)
	}
}

func TestEvaluateCardShape_OneOrderForEachCriterionOverTheLimit(t *testing.T) {
	t.Parallel()
	c := shapeCard(10, 4, 10)
	c.Criteria[1].Description = strings.Repeat("x", 450)
	c.Criteria[3].Description = strings.Repeat("x", 1234)
	v := kanban.EvaluateCardShape(c, 0)
	want := []string{
		"Criterion 2 is 450 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
		"Criterion 4 is 1,234 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
	}
	if !reflect.DeepEqual(v.Orders, want) || v.SplitRequired || v.Shape.LongestCriterionChars != 1234 {
		t.Fatalf("orders = %q, split = %v, longest = %d", v.Orders, v.SplitRequired, v.Shape.LongestCriterionChars)
	}
}

func TestEvaluateCardShape_SeveralLimitsOverAtOnce(t *testing.T) {
	t.Parallel()
	c := shapeCard(12345, 9, 10)
	c.Criteria[0].Description = strings.Repeat("x", 500)
	v := kanban.EvaluateCardShape(c, 7)
	want := []string{
		"Description is 12,345 characters, over the limit of 1,000: move the spec to a vault doc and link it.",
		"Criterion 1 is 500 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
		"Criteria are 9, over the limit of 6: " + epicSuffix,
		"Cardtasks are 7, over the limit of 4: " + epicSuffix,
	}
	if !v.SplitRequired || !reflect.DeepEqual(v.Orders, want) {
		t.Fatalf("orders = %q, want %q", v.Orders, want)
	}
}

func TestEvaluateCardShape_OrdersAreOneShortSentence(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1001, 12345, 123456, 1234567} {
		c := shapeCard(n, 99, 0)
		for i := range c.Criteria {
			c.Criteria[i].Description = strings.Repeat("x", n)
		}
		v := kanban.EvaluateCardShape(c, 99)
		if len(v.Orders) != 1+99+1+1 {
			t.Fatalf("n=%d: %d orders, want 102", n, len(v.Orders))
		}
		for _, o := range v.Orders {
			if words := len(strings.Fields(o)); words > 20 {
				t.Errorf("order has %d words, want at most 20: %q", words, o)
			}
			if strings.Count(o, ". ") != 0 || strings.Count(o, ".") != 1 || !strings.HasSuffix(o, ".") {
				t.Errorf("order is not one sentence: %q", o)
			}
		}
	}
}

func TestEvaluateCardShape_GroupsThousands(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{1001: "1,001", 9800: "9,800", 12345: "12,345", 123456: "123,456", 1234567: "1,234,567"} {
		v := kanban.EvaluateCardShape(shapeCard(n, 0, 0), 0)
		if !strings.HasPrefix(v.Orders[0], "Description is "+want+" characters,") {
			t.Errorf("n=%d: order %q does not name %s", n, v.Orders[0], want)
		}
	}
}

func TestEvaluateCardShape_ShapeHasEightNumbersAndTheLimits(t *testing.T) {
	t.Parallel()
	v := kanban.EvaluateCardShape(shapeCard(100, 3, 50), 2)
	want := kanban.CardShape{DescriptionChars: 100, LongestCriterionChars: 50, Criteria: 3, Tasks: 2,
		MaxDescriptionChars: 1000, MaxCriterionChars: 400, MaxCriteria: 6, MaxTasks: 4}
	if v.Shape != want {
		t.Fatalf("shape = %+v, want %+v", v.Shape, want)
	}
	raw, err := json.Marshal(v.Shape)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]float64
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatalf("shape is not an object of numbers: %v (%s)", err, raw)
	}
	for _, k := range []string{"description_chars", "longest_criterion_chars", "criteria", "tasks", "max_description_chars", "max_criterion_chars", "max_criteria", "max_tasks"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("missing key %q in %s", k, raw)
		}
	}
	if len(keys) != 8 {
		t.Errorf("shape has %d keys, want 8: %s", len(keys), raw)
	}
}

func TestEvaluateCardShape_IsDeterministicAndDoesNotChangeTheCard(t *testing.T) {
	t.Parallel()
	c := shapeCard(5000, 7, 450)
	// A deep copy: the Criteria slice of a plain copy would share its array with the card.
	before := kanban.Card{Description: c.Description, Criteria: append([]kanban.Criterion(nil), c.Criteria...)}
	a, b := kanban.EvaluateCardShape(c, 5), kanban.EvaluateCardShape(c, 5)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("two calls differ: %+v and %+v", a, b)
	}
	if !reflect.DeepEqual(before, c) {
		t.Fatal("the card was changed")
	}
}
