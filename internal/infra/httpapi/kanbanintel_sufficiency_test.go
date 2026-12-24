package httpapi_test

// CD-GROOMING-DET-CARD-SUFFICIENCY, task T02: the sufficiency of a card over HTTP.
//   - grooming-validate under v2 answers at once, with the orders and no model call, for a card that is not sufficient.
//   - The move of a card from grooming to ready is refused with 422 and the orders under v2, with the real card service,
//     the real workspace service, the real owner update and the real policy source.
// Under v1 nothing changes: the golden files and the tests below prove it.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// sufficientVariants gives each card of the old format what a sufficient card has: a title, a description of at least 40
// characters, a ref that ends in .md and 2 criteria. Under v2 these cards go through the model path.
func sufficientVariants() []goldenCase {
	var out []goldenCase
	for _, c := range goldenCases() {
		v := c
		v.name = "sufficient_" + c.name
		v.card.Title = "A card that says what it is about"
		v.card.ScopeDoc = "12-Scope-Docs/x.md"
		if n := len([]rune(v.card.Description)); n < 40 {
			v.card.Description += strings.Repeat(".", 40-n)
		}
		cs := append([]kanban.Criterion(nil), v.card.Criteria...)
		for len(cs) < kanban.MinCriteria {
			cs = append(cs, kanban.Criterion{Description: "a criterion"})
		}
		v.card.Criteria = cs
		out = append(out, v)
	}
	return out
}

const (
	orderRef     = "The card has no ref to the vault doc: link a path that ends in .md with kanban_card-scope-doc."
	orderShortD  = "The description is too short (5 of 40 characters): say what the card is about."
	orderOneCrit = "The criteria list is too short (1 of 2): add them with kanban_card-criteria-add."
	orderPlainTx = "The description holds acceptance criteria as plain text: move them to the criteria list."
)

// insufficientCase is a card that is sufficient, with one change that makes it miss an item.
func insufficientCase(change func(*kanban.Card)) goldenCase {
	c := goldenCase{
		name:  "sufficiency",
		card:  goldenCard("A card that says what it is about", "A description of enough characters for the minimum of forty.", "first criterion", "second criterion"),
		tasks: goldenTaskList(cardtaskdomain.StatusReady, cardtaskdomain.StatusReady),
	}
	c.card.ScopeDoc = "12-Scope-Docs/x.md"
	if change != nil {
		change(&c.card)
	}
	return c
}

func ordersOf(t *testing.T, body string) []string {
	t.Helper()
	var a struct {
		Orders []string `json:"orders"`
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	return a.Orders
}

func TestGroomingValidate_V2OrdersACardThatIsNotSufficientAndSkipsTheModel(t *testing.T) {
	cases := []struct {
		name   string
		change func(*kanban.Card)
		order  string
	}{
		{"no ref", func(c *kanban.Card) { c.ScopeDoc = "" }, orderRef},
		{"a ref that is not an md path", func(c *kanban.Card) { c.ScopeDoc = "12-Scope-Docs/x" }, orderRef},
		{"a short description", func(c *kanban.Card) { c.Description = "short" }, orderShortD},
		{"one criterion", func(c *kanban.Card) { c.Criteria = c.Criteria[:1] }, orderOneCrit},
		{"criteria as plain text", func(c *kanban.Card) { c.Description += "\nAcceptance criteria:\n- one" }, orderPlainTx},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := runGoldenGrooming(t, insufficientCase(tc.change), withPolicy(fixedPolicy(workspace.CardPolicyV2)))
			top := keysOf(t, got.Body)
			for _, k := range []string{"orders", "shape", "split_required"} {
				if _, has := top[k]; !has {
					t.Fatalf("the answer has no field %q: %s", k, got.Body)
				}
			}
			found := false
			for _, o := range ordersOf(t, got.Body) {
				if o == tc.order {
					found = true
				}
			}
			if !found || !strings.Contains(got.Body, `"blocked":true`) || !strings.Contains(got.Body, `"groomed":false`) || strings.Contains(got.Body, `"split_required":true`) {
				t.Fatalf("want the order %q, blocked true, groomed false and no epic: %s", tc.order, got.Body)
			}
			if got.ModelCalls != 0 || len(got.Gates) != 0 || len(got.Meta) != 0 {
				t.Fatalf("a card with orders made %d model calls, saved %d gates and wrote %d metadata", got.ModelCalls, len(got.Gates), len(got.Meta))
			}
		})
	}
}

func TestGroomingValidate_V2OfASufficientCardRunsTheModelPathWithNoOrders(t *testing.T) {
	got := runGoldenGrooming(t, insufficientCase(nil), withPolicy(fixedPolicy(workspace.CardPolicyV2)))
	if _, has := keysOf(t, got.Body)["orders"]; has {
		t.Fatalf("a sufficient card has orders: %s", got.Body)
	}
	if got.ModelCalls == 0 || !strings.Contains(got.Body, `"groomed":true`) {
		t.Fatalf("a sufficient card did not go through the model path (calls %d): %s", got.ModelCalls, got.Body)
	}
}

// The orders of the shape come first, then the orders of the sufficiency, each in its fixed order.
func TestGroomingValidate_V2GivesTheShapeOrdersFirstThenTheSufficiencyOrders(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.Description = strings.Repeat("a", 1200)
		c.ScopeDoc = ""
		c.Criteria = c.Criteria[:1]
	})
	got := runGoldenGrooming(t, c, withPolicy(fixedPolicy(workspace.CardPolicyV2)))
	orders := ordersOf(t, got.Body)
	want := []string{
		"Description is 1,200 characters, over the limit of 1,000: move the spec to a vault doc and link it.",
		orderRef,
		orderOneCrit,
	}
	if strings.Join(orders, "|") != strings.Join(want, "|") {
		t.Fatalf("orders = %q, want %q", orders, want)
	}
}

// Under v1 the same card that is not sufficient gets the old answer: no orders, and the model runs.
func TestGroomingValidate_V1OfACardThatIsNotSufficientIsTheOldAnswer(t *testing.T) {
	// A handler with no policy source, and a handler with a source that says v1, give the old answer for each card.
	for _, change := range []func(*kanban.Card){
		func(c *kanban.Card) { c.ScopeDoc = "" },
		func(c *kanban.Card) { c.Description = "short" },
		func(c *kanban.Card) { c.Criteria = c.Criteria[:1] },
	} {
		got := runGoldenGrooming(t, insufficientCase(change), nil)
		if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
			t.Fatalf("v1 gave orders or skipped the model (calls %d): %s", got.ModelCalls, got.Body)
		}
		got = runGoldenGrooming(t, insufficientCase(change), withPolicy(fixedPolicy(workspace.CardPolicyV1)))
		if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
			t.Fatalf("an explicit v1 gave orders or skipped the model (calls %d): %s", got.ModelCalls, got.Body)
		}
	}
}

// --- The move from grooming to ready, with the real services -----------------------------------------------------------

// guardBoard is a board with no limit on any column.
type guardBoard struct{ kanban.BoardRepo }

func (guardBoard) GetBoard(context.Context, string) (kanban.Board, error) { return kanban.Board{}, nil }

// MoveCard stores the new status of a card in the in-memory repository of the card tools tests.
func (g *guardCards) MoveCard(_ context.Context, id string, to kanban.CardStatus) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.cards[id]
	if !ok {
		return kanban.ErrNotFound
	}
	c.Status = to
	g.cards[id] = c
	return nil
}

func TestSufficiencyWiring_TheMoveToReadyFollowsThePolicyOfTheWorkspace(t *testing.T) {
	ctx := context.Background()
	wsRepo := newWiringRepo()
	wsSvc := appworkspace.NewWorkspaceService(wsRepo, nil)
	owner := wshttp.NewWorkspaceHandlers(wsSvc, nil)
	src := appworkspace.CardPolicySourceFor(wsRepo)

	cards := newGuardCards()
	cardSvc := kbapp.NewCardService(kbapp.CardPorts{Reader: cards, Writer: cards, Criteria: cards, Board: guardBoard{}}, guardClock{}, wiringWS).
		WithCardPolicyV2(appworkspace.CardPolicyV2Check(src, wiringWS))
	srv := newServer(fakeCardReader{}, cardSvc, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	store := func(id string, withRef bool) {
		t.Helper()
		c := kanban.Card{ID: id, Title: "A card that says what it is about", Description: strings.Repeat("d", 40), Status: kanban.StatusGrooming,
			Priority: kanban.PriorityHigh, Criteria: []kanban.Criterion{{Description: "first"}, {Description: "second"}}}
		if withRef {
			c.ScopeDoc = "12-Scope-Docs/x.md"
		}
		if err := cards.SaveCard(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id string) kanban.CardStatus { c, _ := cards.card(id); return c.Status }
	move := func(id string) (int, string) {
		return guardPost(t, srv.URL, "kanban.card-move", map[string]any{"id": id, "to": "ready"})
	}

	if _, err := wsSvc.Register(ctx, wiringWS, "boot", t.TempDir()); err != nil { // a new workspace: v2
		t.Fatal(err)
	}

	// v2: a card with no ref cannot leave grooming. It stays, and the answer has the order.
	store("CD-S1", false)
	code, body := move("CD-S1")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, orderRef) || !strings.Contains(body, "card is not sufficient") {
		t.Fatalf("v2 move of a card with no ref: %d %s, want 422 with the order", code, body)
	}
	if status("CD-S1") != kanban.StatusGrooming {
		t.Fatalf("a refused move changed the status to %s", status("CD-S1"))
	}
	// The owner of the card links the ref, and the card moves.
	if code, body := guardPost(t, srv.URL, "kanban.card-scope-doc", map[string]any{"id": "CD-S1", "path": "12-Scope-Docs/x.md"}); code != http.StatusOK {
		t.Fatalf("scope-doc: %d %s", code, body)
	}
	if code, body := move("CD-S1"); code != http.StatusOK || status("CD-S1") != kanban.StatusReady {
		t.Fatalf("v2 move of a sufficient card: %d %s, status %s", code, body, status("CD-S1"))
	}

	// v1: the owner moves the workspace back. A card with no ref moves, as before.
	ownerUpdate(t, owner, "v1")
	store("CD-S2", false)
	if code, body := move("CD-S2"); code != http.StatusOK || status("CD-S2") != kanban.StatusReady {
		t.Fatalf("v1 move of a card with no ref: %d %s, status %s", code, body, status("CD-S2"))
	}

	// v2 again: the next card with no ref is refused. The card that is already in ready is not touched.
	ownerUpdate(t, owner, "v2")
	store("CD-S3", false)
	if code, body := move("CD-S3"); code != http.StatusUnprocessableEntity {
		t.Fatalf("v2 again, move of a card with no ref: %d %s, want 422", code, body)
	}
	if status("CD-S2") != kanban.StatusReady {
		t.Fatalf("the card that was moved under v1 changed to %s", status("CD-S2"))
	}
}
