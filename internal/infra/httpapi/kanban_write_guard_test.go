package httpapi_test

// CD-GROOMING-DET-WRITE-GUARD, task T02: the card tools over HTTP, with the real card service, the real workspace
// service, the real owner update and the real policy source. A text over a limit is refused with 422 and the order
// under v2, and it is accepted under v1, as before.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// guardCards is an in-memory card repository for the card service. A read gives a copy, as the database does.
// The interfaces are embedded for the methods that these tests do not use.
type guardCards struct {
	kanban.CardReader
	kanban.CardWriter
	kanban.CardCriteriaWriter
	mu    sync.Mutex
	cards map[string]kanban.Card
	seq   int
}

func newGuardCards() *guardCards { return &guardCards{cards: map[string]kanban.Card{}} }

func (g *guardCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	c.Criteria = append([]kanban.Criterion(nil), c.Criteria...)
	return c, nil
}

func (g *guardCards) SaveCard(_ context.Context, c kanban.Card) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	c.Criteria = append([]kanban.Criterion(nil), c.Criteria...)
	g.cards[c.ID] = c
	return nil
}

func (g *guardCards) GenerateCardID(context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	return fmt.Sprintf("CD-GEN-%d", g.seq), nil
}

func (g *guardCards) AddCriterion(_ context.Context, id, description string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.cards[id]
	if !ok {
		return kanban.ErrNotFound
	}
	c.Criteria = append(append([]kanban.Criterion(nil), c.Criteria...), kanban.Criterion{Description: description})
	g.cards[id] = c
	return nil
}

func (g *guardCards) card(id string) (kanban.Card, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.cards[id]
	return c, ok
}

type guardClock struct{}

func (guardClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

// postJSON posts a body to a card tool and returns the status and the body text.
func guardPost(t *testing.T, base, tool string, body map[string]any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	resp := post(t, base+"/tools/"+tool, string(raw))
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

const (
	longDesc   = "Description is 1,200 characters, over the limit of 1,000: move the spec to a vault doc and link it."
	longCrit   = "Criterion 1 is 401 characters, over the limit of 400: shorten it, and move the detail to the vault doc."
	manyCrit   = "Criteria are 7, over the limit of 6: split the card into an epic, one concern for each card."
	refusalTxt = "card text is over a limit"
)

// TestWriteGuardWiring_TheCardToolsFollowThePolicyOfTheWorkspace runs the five card tools under v2, under v1 and under
// v2 again. The owner changes the policy through the real workspace.update handler.
func TestWriteGuardWiring_TheCardToolsFollowThePolicyOfTheWorkspace(t *testing.T) {
	wsRepo := newWiringRepo()
	wsSvc := appworkspace.NewWorkspaceService(wsRepo, nil)
	owner := wshttp.NewWorkspaceHandlers(wsSvc, nil)
	src := appworkspace.CardPolicySourceFor(wsRepo)

	cards := newGuardCards()
	cardSvc := kbapp.NewCardService(kbapp.CardPorts{Reader: cards, Writer: cards, Criteria: cards}, guardClock{}, wiringWS).
		WithCardPolicyV2(appworkspace.CardPolicyV2Check(src, wiringWS))
	srv := newServer(fakeCardReader{}, cardSvc, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	if _, err := wsSvc.Register(context.Background(), wiringWS, "boot", t.TempDir()); err != nil { // a new workspace: v2
		t.Fatal(err)
	}
	long := strings.Repeat("a", 1200)

	// A good card, to write to.
	if code, body := guardPost(t, srv.URL, "kanban.card-create", map[string]any{"workspace_id": wiringWS, "id": "CD-OK", "title": "T", "description": "short", "priority": "high"}); code != http.StatusOK {
		t.Fatalf("create of a good card: %d %s", code, body)
	}

	// --- v2: every tool refuses with 422 and the order, and stores nothing.
	refused := func(step, tool string, body map[string]any, want string) {
		t.Helper()
		code, text := guardPost(t, srv.URL, tool, body)
		if code != http.StatusUnprocessableEntity || !strings.Contains(text, want) || !strings.Contains(text, refusalTxt) {
			t.Fatalf("%s: %s gave %d %s, want 422 with %q", step, tool, code, text, want)
		}
	}
	refused("v2", "kanban.card-create", map[string]any{"workspace_id": wiringWS, "id": "CD-LONG", "title": "T", "priority": "high", "description": long}, longDesc)
	refused("v2", "kanban.card-create", map[string]any{"workspace_id": wiringWS, "title": "T", "priority": "high", "criteria": []string{strings.Repeat("b", 401)}}, longCrit)
	refused("v2", "kanban.card-update", map[string]any{"id": "CD-OK", "title": "changed", "description": long}, longDesc)
	refused("v2", "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": strings.Repeat("b", 401)}, longCrit)
	refused("v2", "kanban.card-field-set", map[string]any{"id": "CD-OK", "key": "description", "value": long}, longDesc)
	refused("v2", "kanban.card-array-op", map[string]any{"id": "CD-OK", "array": "ac", "op": "add", "value": strings.Repeat("b", 401)}, longCrit)
	if _, has := cards.card("CD-LONG"); has || cards.seq != 0 {
		t.Fatalf("a refused create stored a card or used an id number (seq=%d)", cards.seq)
	}
	if c, _ := cards.card("CD-OK"); c.Title != "T" || c.Description != "short" || len(c.Criteria) != 0 {
		t.Fatalf("a refused call changed the good card: %+v", c)
	}
	// A 7th criterion is refused as a count, with the epic order.
	for i := 0; i < 6; i++ {
		if code, body := guardPost(t, srv.URL, "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": fmt.Sprintf("criterion %d", i+1)}); code != http.StatusOK {
			t.Fatalf("criterion %d: %d %s", i+1, code, body)
		}
	}
	refused("v2", "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": "the seventh"}, manyCrit)

	// --- v1: the owner moves the workspace back. The old format is accepted again, as before.
	ownerUpdate(t, owner, "v1")
	if code, body := guardPost(t, srv.URL, "kanban.card-create", map[string]any{"workspace_id": wiringWS, "id": "CD-LONG", "title": "T", "priority": "high", "description": long}); code != http.StatusOK {
		t.Fatalf("v1 create of a long card: %d %s", code, body)
	}
	if c, ok := cards.card("CD-LONG"); !ok || len(c.Description) != 1200 {
		t.Fatalf("the long card was not stored under v1: %+v", c)
	}
	if code, body := guardPost(t, srv.URL, "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": strings.Repeat("b", 900)}); code != http.StatusOK {
		t.Fatalf("v1 criteria-add of a long 7th criterion: %d %s", code, body)
	}

	// --- v2 again: the old card is not blocked. A write that changes no text passes. A new long text is refused.
	ownerUpdate(t, owner, "v2")
	if code, body := guardPost(t, srv.URL, "kanban.card-update", map[string]any{"id": "CD-LONG", "title": "a new title"}); code != http.StatusOK {
		t.Fatalf("v2 title update of an old long card: %d %s", code, body)
	}
	refused("v2 again", "kanban.card-update", map[string]any{"id": "CD-LONG", "description": strings.Repeat("x", 1200)}, longDesc)
	refused("v2 again", "kanban.card-create", map[string]any{"workspace_id": wiringWS, "id": "CD-LONG2", "title": "T", "priority": "high", "description": long}, longDesc)
	if code, body := guardPost(t, srv.URL, "kanban.card-update", map[string]any{"id": "CD-LONG", "description": "short again"}); code != http.StatusOK {
		t.Fatalf("v2 fix of an old long card: %d %s", code, body)
	}
}

// TestWriteGuardWiring_WithNoPolicySourceTheCardToolsAreV1: a card service with no guard writes any text.
func TestWriteGuardWiring_WithNoPolicySourceTheCardToolsAreV1(t *testing.T) {
	cards := newGuardCards()
	cardSvc := kbapp.NewCardService(kbapp.CardPorts{Reader: cards, Writer: cards, Criteria: cards}, guardClock{}, wiringWS)
	srv := newServer(fakeCardReader{}, cardSvc, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()
	code, body := guardPost(t, srv.URL, "kanban.card-create", map[string]any{"workspace_id": wiringWS, "id": "CD-OLD", "title": "T", "priority": "high", "description": strings.Repeat("a", 10000), "criteria": []string{strings.Repeat("b", 900)}})
	if code != http.StatusOK {
		t.Fatalf("create with no guard: %d %s", code, body)
	}
	if c, ok := cards.card("CD-OLD"); !ok || len(c.Description) != 10000 {
		t.Fatalf("stored card = %+v", c)
	}
}
