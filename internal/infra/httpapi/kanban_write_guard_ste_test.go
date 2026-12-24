package httpapi_test

// CD-GROOMING-DET-STE-CHECK, task T03: the card tools over HTTP with the real chain (card service, workspace service,
// owner update, policy source). Under v2 a text that breaks the STE rules is refused with 422 and the same orders as
// grooming-validate, and nothing is stored. Under v1 any text is written as before, in any language.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

const (
	ptText = "Isto não funciona."
	ptTail = `Write the sentence that starts with "Isto não funciona" in English.`

	long26Order = `Description: Shorten the sentence that starts with "word word word word word". It has 26 words and the limit is 25.`
)

// long26 is one sentence of 26 words: over the limit of 25 words for a description.
var long26 = strings.TrimSpace(strings.Repeat("word ", 26)) + "."

// steEnv is a card service with the guard on, behind the card tools. The owner changes the policy of the workspace.
type steEnv struct {
	t     *testing.T
	base  string
	cards *guardCards
	owner *wshttp.WorkspaceHandlers
}

// newSTEEnv gives a new workspace, so the policy is v2.
func newSTEEnv(t *testing.T) steEnv {
	t.Helper()
	wsRepo := newWiringRepo()
	wsSvc := appworkspace.NewWorkspaceService(wsRepo, nil)
	src := appworkspace.CardPolicySourceFor(wsRepo)
	cards := newGuardCards()
	cardSvc := kbapp.NewCardService(kbapp.CardPorts{Reader: cards, Writer: cards, Criteria: cards}, guardClock{}, wiringWS).
		WithCardPolicyV2(appworkspace.CardPolicyV2Check(src, wiringWS))
	srv := newServer(fakeCardReader{}, cardSvc, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	t.Cleanup(srv.Close)
	if _, err := wsSvc.Register(context.Background(), wiringWS, "boot", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return steEnv{t: t, base: srv.URL, cards: cards, owner: wshttp.NewWorkspaceHandlers(wsSvc, nil)}
}

// ok runs a tool and expects 200.
func (e steEnv) ok(step, tool string, body map[string]any) {
	e.t.Helper()
	if code, text := guardPost(e.t, e.base, tool, body); code != http.StatusOK {
		e.t.Fatalf("%s: %s gave %d %s, want 200", step, tool, code, text)
	}
}

// refused runs a tool and expects 422 with the refusal and each order in wants.
func (e steEnv) refused(step, tool string, body map[string]any, wants ...string) {
	e.t.Helper()
	code, raw := guardPost(e.t, e.base, tool, body)
	text := unescaped(raw)
	if code != http.StatusUnprocessableEntity || !strings.Contains(text, refusalTxt) {
		e.t.Fatalf("%s: %s gave %d %s, want 422 with %q", step, tool, code, raw, refusalTxt)
	}
	for _, w := range wants {
		if !strings.Contains(text, w) {
			e.t.Fatalf("%s: %s answer %q has no order %q", step, tool, text, w)
		}
	}
}

// unescaped gives all the strings of a JSON answer, so an order with quotes is found as it was written.
func unescaped(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	var b strings.Builder
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			b.WriteString(x + "\n")
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return b.String()
}

func create(id, description string, criteria ...string) map[string]any {
	m := map[string]any{"workspace_id": wiringWS, "title": "T", "priority": "high", "description": description}
	if id != "" {
		m["id"] = id
	}
	if len(criteria) > 0 {
		m["criteria"] = criteria
	}
	return m
}

// Under v2 each of the five card tools refuses a text that breaks the STE rules.
func TestSTEGuardWiring_UnderV2EveryCardToolRefusesATextThatBreaksTheSTERules(t *testing.T) {
	e := newSTEEnv(t)
	e.ok("a good card", "kanban.card-create", create("CD-OK", "short"))

	e.refused("create", "kanban.card-create", create("CD-PT", ptText), "Description: "+ptTail)
	e.refused("create, id from the sequence", "kanban.card-create", create("", "short", ptText), "Criterion 1: "+ptTail)
	e.refused("update", "kanban.card-update", map[string]any{"id": "CD-OK", "title": "changed", "description": long26}, long26Order)
	e.refused("field-set", "kanban.card-field-set", map[string]any{"id": "CD-OK", "key": "description", "value": ptText}, "Description: "+ptTail)
	e.refused("criteria-add", "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": ptText}, "Criterion 1: "+ptTail)
	e.refused("array-op add", "kanban.card-array-op", map[string]any{"id": "CD-OK", "array": "ac", "op": "add", "value": ptText}, "Criterion 1: "+ptTail)

	if _, has := e.cards.card("CD-PT"); has || e.cards.seq != 0 {
		t.Fatalf("a refused create stored a card or used an id number (seq=%d)", e.cards.seq)
	}
	if c, _ := e.cards.card("CD-OK"); c.Title != "T" || c.Description != "short" || len(c.Criteria) != 0 {
		t.Fatalf("a refused call changed the good card: %+v", c)
	}

	// The same tools write a text in plain English.
	e.ok("update", "kanban.card-update", map[string]any{"id": "CD-OK", "title": "changed", "description": "Fix the text."})
	e.ok("criteria-add", "kanban.card-criteria-add", map[string]any{"id": "CD-OK", "description": "Run the check."})
	e.ok("array-op add", "kanban.card-array-op", map[string]any{"id": "CD-OK", "array": "ac", "op": "add", "value": "Read the report."})
	e.ok("field-set", "kanban.card-field-set", map[string]any{"id": "CD-OK", "key": "description", "value": "Fix the text again."})
	c, _ := e.cards.card("CD-OK")
	if c.Title != "changed" || c.Description != "Fix the text again." || len(c.Criteria) != 2 {
		t.Fatalf("stored card = %+v", c)
	}
}

// Under v1 a card in Portuguese is written as before, by each tool, and the stored text is the text that was sent.
func TestSTEGuardWiring_UnderV1APortugueseCardIsWrittenUkarefore(t *testing.T) {
	e := newSTEEnv(t)
	ownerUpdate(t, e.owner, "v1")

	e.ok("create", "kanban.card-create", create("CD-PT", ptText, ptText))
	if c, _ := e.cards.card("CD-PT"); c.Description != ptText || len(c.Criteria) != 1 || c.Criteria[0].Description != ptText {
		t.Fatalf("stored card = %+v", c)
	}
	e.ok("update", "kanban.card-update", map[string]any{"id": "CD-PT", "description": "Outra descrição que não é inglês."})
	e.ok("field-set", "kanban.card-field-set", map[string]any{"id": "CD-PT", "key": "description", "value": "Mais um texto em português."})
	e.ok("criteria-add", "kanban.card-criteria-add", map[string]any{"id": "CD-PT", "description": "O critério é aprovado."})
	e.ok("array-op add", "kanban.card-array-op", map[string]any{"id": "CD-PT", "array": "ac", "op": "add", "value": "Outro critério não muda."})

	c, _ := e.cards.card("CD-PT")
	if c.Description != "Mais um texto em português." || len(c.Criteria) != 3 || c.Criteria[1].Description != "O critério é aprovado." || c.Criteria[2].Description != "Outro critério não muda." {
		t.Fatalf("stored card = %+v: v1 must write the text as it was sent", c)
	}
}

// Under v2 a card that was written in Portuguese under v1 is not blocked: only the text that a call writes is checked.
func TestSTEGuardWiring_UnderV2OnlyTheTextThatTheCallWritesIsChecked(t *testing.T) {
	e := newSTEEnv(t)
	ownerUpdate(t, e.owner, "v1")
	e.ok("old card", "kanban.card-create", create("CD-PT", ptText, ptText))
	ownerUpdate(t, e.owner, "v2")

	e.ok("title", "kanban.card-update", map[string]any{"id": "CD-PT", "title": "New title"})
	e.ok("the same description sent again", "kanban.card-update", map[string]any{"id": "CD-PT", "description": ptText})
	e.ok("a good criterion", "kanban.card-criteria-add", map[string]any{"id": "CD-PT", "description": "Run the check."})

	// A copy of the old Portuguese criterion is a new write of that text.
	e.refused("a copy of an old criterion", "kanban.card-criteria-add", map[string]any{"id": "CD-PT", "description": ptText}, "Criterion 3: "+ptTail)
	e.refused("a new description in Portuguese", "kanban.card-update", map[string]any{"id": "CD-PT", "description": "Outra descrição não funciona."},
		`Description: Write the sentence that starts with "Outra descrição não funciona" in English.`)

	// A fix passes, and the old criterion stays as it was.
	e.ok("a fix", "kanban.card-update", map[string]any{"id": "CD-PT", "description": "Fix the text."})
	c, _ := e.cards.card("CD-PT")
	if c.Description != "Fix the text." || len(c.Criteria) != 2 || c.Criteria[0].Description != ptText || c.Criteria[1].Description != "Run the check." {
		t.Fatalf("stored card = %+v", c)
	}
}
