package httpapi_test

// CD-GROOMING-CARD-SHAPE-ORDERS, CD-GROOMING-DET-BRIEF-ORDERS: HTTP-level tests proving that kanban.grooming-validate
// checks the shape of a card (the length of the description and of each criterion, the number of criteria and of
// cardtasks) before any model call. A card over a limit gets its orders at once, and the model is not called.
// A card within the limits gets the same answer as before, with a shape block.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

const shapeLowClassifier = `{
	"requires_sdd_tla": false,
	"reason": "simple card",
	"risk_factors": [],
	"complexity_profile": {
		"concurrency": "none", "state_machine": "none", "distribution": "none",
		"security": "none", "data_integrity": "none", "algorithmic": "none"
	}
}`

// shapeTasks serves a fixed list of cardtasks. grooming-validate calls only ListByCard.
type shapeTasks struct {
	cardtaskdomain.CardTaskRepository
	list []cardtaskdomain.CardTask
}

func (s shapeTasks) ListByCard(context.Context, string) ([]cardtaskdomain.CardTask, error) {
	return s.list, nil
}

func shapeTaskList(statuses ...cardtaskdomain.TaskStatus) []cardtaskdomain.CardTask {
	out := make([]cardtaskdomain.CardTask, 0, len(statuses))
	for i, st := range statuses {
		out = append(out, cardtaskdomain.CardTask{ID: "T" + string(rune('A'+i)), CardID: "CD-SHAPE-1", Status: st})
	}
	return out
}

// shapeCard has a description of descRunes runes and n criteria of critRunes runes each. It has a title and a ref to
// the vault doc, so that the shape is the only thing that a test of the limits has to look at (the sufficiency of the
// card is tested in kanbanintel_sufficiency_test.go).
func shapeCard(descRunes, n, critRunes int) kanban.Card {
	c := kanban.Card{Title: "shape test card", Description: strings.Repeat("a", descRunes), ScopeDoc: "12-Scope-Docs/shape.md"}
	for i := 0; i < n; i++ {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: strings.Repeat("b", critRunes)})
	}
	return c
}

// shapeV2Policy puts every workspace on card policy v2: the shape check is a v2 rule.
func shapeV2Policy(context.Context, string) workspace.CardPolicy { return workspace.CardPolicyV2 }

func buildShapeServer(t *testing.T, card kanban.Card, tasks []cardtaskdomain.CardTask, reasoner inference.LocalInference, gates *recordingGateRepo) *httptest.Server {
	t.Helper()
	d := httpapi.KanbanIntelDeps{
		WorkspaceID: "WS-BOOT",
		Gates:       gates,
		// The same fake backs the verify layer and the hint generator, so no test reaches a real model.
		Completer:    reasoner,
		CardPolicy:   shapeV2Policy,
		CardsFactory: func(string) kanban.CardReader { return antithesisTestCardReader{card: card} },
		MetaFactory:  func(string) kanban.CardMetadataWriter { return &stubCardMeta21{} },
	}
	if tasks != nil {
		d.CardTasksFactory = func(string) cardtaskdomain.CardTaskRepository { return shapeTasks{list: tasks} }
	}
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner).Register(mux)
	return httptest.NewServer(mux)
}

type shapeAnswer struct {
	Groomed       bool     `json:"groomed"`
	Blocked       bool     `json:"blocked"`
	SplitRequired bool     `json:"split_required"`
	Orders        []string `json:"orders"`
	Shape         struct {
		DescriptionChars      int `json:"description_chars"`
		LongestCriterionChars int `json:"longest_criterion_chars"`
		Criteria              int `json:"criteria"`
		Tasks                 int `json:"tasks"`
		MaxDescriptionChars   int `json:"max_description_chars"`
		MaxCriterionChars     int `json:"max_criterion_chars"`
		MaxCriteria           int `json:"max_criteria"`
		MaxTasks              int `json:"max_tasks"`
	} `json:"shape"`
	SuggestedTasks []struct {
		Name string `json:"name"`
	} `json:"suggested_tasks"`
}

// askShape posts grooming-validate and returns the typed answer and the raw top-level fields.
func askShape(t *testing.T, srv *httptest.Server) (shapeAnswer, map[string]json.RawMessage) {
	t.Helper()
	resp := postGroomingValidate(t, srv, "CD-SHAPE-1")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var a shapeAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatalf("decode: %v (%s)", err, raw)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	return a, top
}

func shapeModelCalls(r *sequencedInference) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func shapeGateCount(g *recordingGateRepo) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.names)
}

func TestGroomingValidate_Shape_OversizedDescriptionSkipsTheModel(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	gates := &recordingGateRepo{}
	srv := buildShapeServer(t, shapeCard(1200, 2, 10), nil, reasoner, gates)
	defer srv.Close()

	a, top := askShape(t, srv)
	if !a.Blocked || a.Groomed {
		t.Fatalf("blocked=%v groomed=%v, want true false", a.Blocked, a.Groomed)
	}
	if a.SplitRequired {
		t.Fatal("a long description is not an epic: split_required must be false")
	}
	want := "Description is 1,200 characters, over the limit of 1,000: move the spec to a vault doc and link it."
	if len(a.Orders) != 1 || a.Orders[0] != want {
		t.Fatalf("orders = %q, want [%q]", a.Orders, want)
	}
	sh := a.Shape
	if sh.DescriptionChars != 1200 || sh.LongestCriterionChars != 10 || sh.Criteria != 2 || sh.Tasks != 0 ||
		sh.MaxDescriptionChars != 1000 || sh.MaxCriterionChars != 400 || sh.MaxCriteria != 6 || sh.MaxTasks != 4 {
		t.Fatalf("shape = %+v", sh)
	}
	if n := shapeModelCalls(reasoner); n != 0 {
		t.Fatalf("the model was called %d times for an oversized card, want 0", n)
	}
	if n := shapeGateCount(gates); n != 0 {
		t.Fatalf("%d gates were saved for an oversized card, want 0", n)
	}
	if _, ok := top["orders"]; !ok {
		t.Fatal("the answer has no orders field")
	}
}

func TestGroomingValidate_Shape_LongCriterionGetsItsOrderAndSkipsTheModel(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	card := shapeCard(100, 3, 10)
	card.Criteria[1].Description = strings.Repeat("c", 450)
	srv := buildShapeServer(t, card, nil, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, _ := askShape(t, srv)
	want := "Criterion 2 is 450 characters, over the limit of 400: shorten it, and move the detail to the vault doc."
	if !a.Blocked || a.SplitRequired || len(a.Orders) != 1 || a.Orders[0] != want || a.Shape.LongestCriterionChars != 450 {
		t.Fatalf("blocked=%v split=%v orders=%q longest=%d", a.Blocked, a.SplitRequired, a.Orders, a.Shape.LongestCriterionChars)
	}
	if n := shapeModelCalls(reasoner); n != 0 {
		t.Fatalf("the model was called %d times, want 0", n)
	}
}

func TestGroomingValidate_Shape_CriteriaAndTasksOverGiveTwoOrders(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	// 5 cardtasks that are not discarded, and 2 that are: only the 5 count.
	tasks := shapeTaskList(cardtaskdomain.StatusDraft, cardtaskdomain.StatusReady, cardtaskdomain.StatusDoing, cardtaskdomain.StatusDraft, cardtaskdomain.StatusDraft,
		cardtaskdomain.StatusDiscarded, cardtaskdomain.StatusDiscarded)
	srv := buildShapeServer(t, shapeCard(100, 7, 10), tasks, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, _ := askShape(t, srv)
	want := []string{
		"Criteria are 7, over the limit of 6: split the card into an epic, one concern for each card.",
		"Cardtasks are 5, over the limit of 4: split the card into an epic, one concern for each card.",
	}
	if !a.SplitRequired || !a.Blocked || strings.Join(a.Orders, "|") != strings.Join(want, "|") {
		t.Fatalf("split=%v blocked=%v orders=%q, want %q", a.SplitRequired, a.Blocked, a.Orders, want)
	}
	if a.Shape.Tasks != 5 {
		t.Fatalf("shape.tasks = %d, want 5 (discarded cardtasks do not count)", a.Shape.Tasks)
	}
	if n := shapeModelCalls(reasoner); n != 0 {
		t.Fatalf("the model was called %d times, want 0", n)
	}
}

func TestGroomingValidate_Shape_DiscardedCardtasksDoNotCountAndTheModelRuns(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	// 4 cardtasks that are not discarded (the limit) and 3 that are: the card is within the limits.
	tasks := shapeTaskList(cardtaskdomain.StatusDraft, cardtaskdomain.StatusDraft, cardtaskdomain.StatusReady, cardtaskdomain.StatusDoing,
		cardtaskdomain.StatusDiscarded, cardtaskdomain.StatusDiscarded, cardtaskdomain.StatusDiscarded)
	srv := buildShapeServer(t, shapeCard(500, 3, 100), tasks, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, top := askShape(t, srv)
	if a.SplitRequired || a.Shape.Tasks != 4 || a.Shape.DescriptionChars != 500 || a.Shape.LongestCriterionChars != 100 {
		t.Fatalf("split=%v shape=%+v, want split false, 4 tasks, a description of 500 and a longest criterion of 100", a.SplitRequired, a.Shape)
	}
	if _, ok := top["orders"]; ok {
		t.Fatal("a card within the limits has an orders field")
	}
	if n := shapeModelCalls(reasoner); n < 1 {
		t.Fatalf("the model layers did not run for a card within the limits (calls = %d)", n)
	}
}

func TestGroomingValidate_Shape_AtTheLimitsTheModelRuns(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	tasks := shapeTaskList(cardtaskdomain.StatusDraft, cardtaskdomain.StatusDraft, cardtaskdomain.StatusDraft, cardtaskdomain.StatusDraft)
	// A description of 1,000, 6 criteria of 400 and 4 cardtasks: every limit is met exactly.
	srv := buildShapeServer(t, shapeCard(1000, 6, 400), tasks, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, _ := askShape(t, srv)
	if a.SplitRequired || len(a.Orders) > 0 || a.Shape.DescriptionChars != 1000 || a.Shape.LongestCriterionChars != 400 {
		t.Fatalf("split=%v orders=%q shape=%+v, want no order at the limits", a.SplitRequired, a.Orders, a.Shape)
	}
	if n := shapeModelCalls(reasoner); n < 1 {
		t.Fatalf("the model did not run at the limits (calls = %d)", n)
	}
}

func TestGroomingValidate_Shape_OversizedCardWithNoCardtasksGetsTheOrdersFirst(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	srv := buildShapeServer(t, shapeCard(1500, 2, 10), []cardtaskdomain.CardTask{}, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, _ := askShape(t, srv)
	if !a.Blocked || len(a.Orders) != 1 {
		t.Fatalf("blocked=%v orders=%q, want the orders first", a.Blocked, a.Orders)
	}
	if len(a.SuggestedTasks) != 0 {
		t.Fatalf("an oversized card got the decompose hint %+v: split it first", a.SuggestedTasks)
	}
}

func TestGroomingValidate_Shape_CardWithNoCardtasksKeepsTheDecomposeAnswerAndGetsTheShape(t *testing.T) {
	t.Parallel()
	reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
	srv := buildShapeServer(t, shapeCard(300, 2, 50), []cardtaskdomain.CardTask{}, reasoner, &recordingGateRepo{})
	defer srv.Close()

	a, _ := askShape(t, srv)
	if !a.Blocked || a.SplitRequired || len(a.SuggestedTasks) != 1 || a.SuggestedTasks[0].Name != "decompose_card_tasks" {
		t.Fatalf("blocked=%v split=%v hints=%+v, want the decompose answer", a.Blocked, a.SplitRequired, a.SuggestedTasks)
	}
	if a.Shape.DescriptionChars != 300 || a.Shape.LongestCriterionChars != 50 || a.Shape.Criteria != 2 || a.Shape.MaxDescriptionChars != 1000 {
		t.Fatalf("shape = %+v, want a description of 300, a longest criterion of 50 and 2 criteria", a.Shape)
	}
	if n := shapeModelCalls(reasoner); n != 0 {
		t.Fatalf("the model was called %d times before the decompose answer, want 0", n)
	}
}

func TestGroomingValidate_Shape_EveryAnswerHasTheShapeBlockWithEightNumbers(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		card      kanban.Card
		tasks     []cardtaskdomain.CardTask
		wantModel bool
	}{
		"oversized":    {shapeCard(1500, 1, 10), nil, false},
		"decompose":    {shapeCard(100, 2, 10), []cardtaskdomain.CardTask{}, false},
		"full verdict": {shapeCard(100, 2, 10), nil, true},
	}
	for name, tc := range cases {
		name, tc := name, tc
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reasoner := &sequencedInference{responses: []string{shapeLowClassifier}}
			srv := buildShapeServer(t, tc.card, tc.tasks, reasoner, &recordingGateRepo{})
			defer srv.Close()
			_, top := askShape(t, srv)
			if ran := shapeModelCalls(reasoner) > 0; ran != tc.wantModel {
				t.Fatalf("the model ran = %v, want %v", ran, tc.wantModel)
			}
			var shape map[string]float64
			if err := json.Unmarshal(top["shape"], &shape); err != nil {
				t.Fatalf("shape is not an object of numbers: %v (%s)", err, top["shape"])
			}
			if len(shape) != 8 {
				t.Fatalf("shape has %d fields, want 8: %s", len(shape), top["shape"])
			}
			if _, ok := top["split_required"]; !ok {
				t.Fatal("no split_required field")
			}
			if _, ok := top["blocked"]; !ok {
				t.Fatal("no blocked field")
			}
		})
	}
}
