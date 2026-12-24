// Tests for CD-GROOMING-DET-DELIVERY-DECOMPOSE: cardtask.decompose under card policy v2 makes one task for each delivery
// of the doc of the card. Under v1 the doc is not read and the tasks come from the criteria, as before.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

const ddRef = "11-Domain-Reference/dd-spec.md"

// ddDocs is a doc port with one doc. It records the ref of each read.
type ddDocs struct {
	text  string
	found bool
	err   error
	refs  []string
}

func (d *ddDocs) ReadDocText(_ context.Context, ref string) (string, bool, error) {
	d.refs = append(d.refs, ref)
	return d.text, d.found, d.err
}

func ddPolicy(p wsdomain.CardPolicy) wsdomain.CardPolicySource {
	return func(context.Context, string) wsdomain.CardPolicy { return p }
}

// ddDoc builds a spec doc whose section Deliveries lists the items.
func ddDoc(items ...string) string {
	var b strings.Builder
	b.WriteString("# Spec\n\n## Problem\nA problem.\n\n## Deliveries\n")
	for i, it := range items {
		fmt.Fprintf(&b, "%d. %s\n", i+1, it)
	}
	return b.String()
}

func ddCard() kanban.Card {
	return kanban.Card{
		ID: "CD-DD-1", Title: "Deliveries", Description: "A card.", ScopeDoc: ddRef,
		Criteria: []kanban.Criterion{{Description: "Given X then first"}, {Description: "Given X then second"}},
	}
}

func ddHandler(card kanban.Card, store *fakeCTStore) *CardTaskDecomposeHandlers {
	cardsFactory := func(string) kanban.CardReader { return &fakeCardReader{card: card} }
	repoFor := func(string) domain.CardTaskRepository { return store }
	return NewCardTaskDecomposeHandlers(cardsFactory, repoFor)
}

func ddRun(t *testing.T, h *CardTaskDecomposeHandlers, req ctDecomposeReq) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewReader(b))
	r.Header.Set("X-Ukar-Workspace", "WS-DD")
	w := httptest.NewRecorder()
	h.handleDecompose(w, r)
	return w
}

func ddTasks(t *testing.T, w *httptest.ResponseRecorder) []domain.CardTask {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var tasks []domain.CardTask
	if err := json.Unmarshal(w.Body.Bytes(), &tasks); err != nil {
		t.Fatalf("decode: %v, body = %s", err, w.Body.String())
	}
	return tasks
}

func TestDecomposeDeliveries_V2MakesOneTaskForEachDelivery(t *testing.T) {
	items := []string{"Zeta delivery text.", "Alpha delivery text.", "Mid delivery text."}
	docs := &ddDocs{text: ddDoc(items...), found: true}
	store := &fakeCTStore{}
	h := ddHandler(ddCard(), store).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), docs)

	tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"}))

	if len(tasks) != len(items) || len(store.saved) != len(items) {
		t.Fatalf("want %d tasks, got %d answered and %d saved", len(items), len(tasks), len(store.saved))
	}
	for i, task := range tasks {
		wantID := fmt.Sprintf("CD-DD-1-T%02d", i+1)
		c := task.Contract
		if task.ID != wantID || c.Unit.Name != fmt.Sprintf("CD-DD-1.Delivery%02d", i+1) || c.CardSummary != items[i] ||
			!reflect.DeepEqual(c.AcceptanceCriteria, []string{items[i]}) {
			t.Errorf("task %d does not follow the delivery %q: id %q, unit %q, summary %q, criteria %q", i, items[i], task.ID, c.Unit.Name, c.CardSummary, c.AcceptanceCriteria)
		}
	}
	if !reflect.DeepEqual(docs.refs, []string{ddRef}) {
		t.Errorf("the doc was read %q, want one read of %q", docs.refs, ddRef)
	}
}

// TestDecomposeDeliveries_V1AndUnwiredKeepTheCriteria is the old format: the tasks come from the criteria and the doc is
// never read.
func TestDecomposeDeliveries_V1AndUnwiredKeepTheCriteria(t *testing.T) {
	docs := &ddDocs{text: ddDoc("One.", "Two.", "Three."), found: true}
	builds := map[string]func(*CardTaskDecomposeHandlers) *CardTaskDecomposeHandlers{
		"policy v1": func(h *CardTaskDecomposeHandlers) *CardTaskDecomposeHandlers {
			return h.WithDeliveries(ddPolicy(wsdomain.CardPolicyV1), docs)
		},
		"no policy":   func(h *CardTaskDecomposeHandlers) *CardTaskDecomposeHandlers { return h.WithDeliveries(nil, docs) },
		"never wired": func(h *CardTaskDecomposeHandlers) *CardTaskDecomposeHandlers { return h },
		"policy unknown": func(h *CardTaskDecomposeHandlers) *CardTaskDecomposeHandlers {
			return h.WithDeliveries(ddPolicy("v3"), docs)
		},
	}
	for name, build := range builds {
		t.Run(name, func(t *testing.T) {
			store := &fakeCTStore{}
			h := build(ddHandler(ddCard(), store))

			tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"}))

			if len(tasks) != 2 {
				t.Fatalf("want 2 tasks, one for each criterion, got %d", len(tasks))
			}
			for i, want := range []string{"Given X then first", "Given X then second"} {
				if !reflect.DeepEqual(tasks[i].Contract.AcceptanceCriteria, []string{want}) {
					t.Errorf("task %d criteria %q, want %q", i, tasks[i].Contract.AcceptanceCriteria, want)
				}
			}
			if len(docs.refs) != 0 {
				t.Errorf("the doc was read: %q", docs.refs)
			}
		})
	}
}

func TestDecomposeDeliveries_V2AnUnusableDocGives422WithTheReason(t *testing.T) {
	cases := []struct {
		name   string
		card   func(*kanban.Card)
		docs   *ddDocs
		want   []string
		noRead bool // the doc must not be read
	}{
		{"no numbered item", nil, &ddDocs{text: ddDoc(), found: true}, []string{"no numbered item", ddRef}, false},
		{"doc missing", nil, &ddDocs{found: false}, []string{"does not exist", ddRef}, false},
		{"doc unreadable", nil, &ddDocs{err: errors.New("disk is full")}, []string{"cannot be read", "disk is full"}, false},
		{"no scope doc", func(c *kanban.Card) { c.ScopeDoc = "" }, &ddDocs{text: ddDoc("One."), found: true}, []string{"no vault doc"}, true},
		{"not a markdown ref", func(c *kanban.Card) { c.ScopeDoc = "notes.txt" }, &ddDocs{text: ddDoc("One."), found: true}, []string{"no vault doc", "notes.txt"}, true},
		{"five deliveries", nil, &ddDocs{text: ddDoc("A.", "B.", "C.", "D.", "E."), found: true}, []string{"5 deliveries", "limit of 4", "split the card into an epic"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			card := ddCard()
			if tc.card != nil {
				tc.card(&card)
			}
			store := &fakeCTStore{}
			h := ddHandler(card, store).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), tc.docs)

			w := ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"})

			if w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422, body = %s", w.Code, w.Body.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(w.Body.String(), want) {
					t.Errorf("the reason must contain %q, body = %s", want, w.Body.String())
				}
			}
			if len(store.saved) != 0 {
				t.Errorf("no fallback to the criteria: %d tasks saved", len(store.saved))
			}
			if tc.noRead && len(tc.docs.refs) != 0 {
				t.Errorf("the doc was read: %q", tc.docs.refs)
			}
		})
	}
}

func TestDecomposeDeliveries_V2FourDeliveriesAreTheLimitAndAreAllowed(t *testing.T) {
	docs := &ddDocs{text: ddDoc("A.", "B.", "C.", "D."), found: true}
	h := ddHandler(ddCard(), &fakeCTStore{}).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), docs)

	tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"}))

	if len(tasks) != 4 || tasks[3].ID != "CD-DD-1-T04" || tasks[3].Contract.CardSummary != "D." {
		t.Fatalf("want 4 tasks that end with T04 for D., got %+v", tasks)
	}
}

func TestDecomposeDeliveries_V2WithUnitsWorksUkareforeAndNeverReadsTheDoc(t *testing.T) {
	docs := &ddDocs{err: errors.New("the doc must not be read")}
	store := &fakeCTStore{}
	h := ddHandler(ddCard(), store).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), docs)

	tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{
		CardID: "CD-DD-1",
		Units:  []ctUnitHintReq{{Name: "pkg.One"}, {Name: "pkg.Two"}},
	}))

	if len(tasks) != 2 || tasks[0].Contract.Unit.Name != "pkg.One" || tasks[1].Contract.Unit.Name != "pkg.Two" {
		t.Fatalf("want the two units of the caller, got %+v", tasks)
	}
	if len(docs.refs) != 0 {
		t.Errorf("the doc was read for a call with units: %q", docs.refs)
	}
}

// TestDecomposeDeliveries_V2NoDocReaderIsAServerFault: a missing vault is a fault of the server (500). It is not a fault
// of the caller (422), and it never falls back to the criteria.
func TestDecomposeDeliveries_V2NoDocReaderIsAServerFault(t *testing.T) {
	store := &fakeCTStore{}
	h := ddHandler(ddCard(), store).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), nil)

	w := ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"})

	// The server logs the cause and hides it from the body, as for every 500.
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d: %s", w.Code, w.Body.String())
	}
	if len(store.saved) != 0 {
		t.Errorf("no fallback to the criteria: %d tasks saved", len(store.saved))
	}
}

// TestDecomposeDeliveries_ThePolicyIsReadForTheTargetWorkspace: the card lives in the target workspace, so its policy
// decides, not the policy of the caller.
func TestDecomposeDeliveries_ThePolicyIsReadForTheTargetWorkspace(t *testing.T) {
	var asked []string
	policy := wsdomain.CardPolicySource(func(_ context.Context, ws string) wsdomain.CardPolicy {
		asked = append(asked, ws)
		if ws == "BACK-END" {
			return wsdomain.CardPolicyV2
		}
		return wsdomain.CardPolicyV1
	})
	docs := &ddDocs{text: ddDoc("Only delivery."), found: true}
	h := ddHandler(ddCard(), &fakeCTStore{}).
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"WS-DD->BACK-END": true}}).
		WithDeliveries(policy, docs)

	tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1", WorkspaceID: "BACK-END"}))

	if !reflect.DeepEqual(asked, []string{"BACK-END"}) {
		t.Errorf("the policy was asked for %q, want only BACK-END", asked)
	}
	if len(tasks) != 1 || tasks[0].Contract.CardSummary != "Only delivery." {
		t.Errorf("the target is on v2: want 1 task for the delivery, got %+v", tasks)
	}
}

// TestDecomposeDeliveries_V2TheRefIsTrimmedBeforeTheRead: a scope doc with spaces at the ends is read at its clean ref.
func TestDecomposeDeliveries_V2TheRefIsTrimmedBeforeTheRead(t *testing.T) {
	card := ddCard()
	card.ScopeDoc = "  " + ddRef + " \n"
	docs := &ddDocs{text: ddDoc("One."), found: true}
	h := ddHandler(card, &fakeCTStore{}).WithDeliveries(ddPolicy(wsdomain.CardPolicyV2), docs)

	tasks := ddTasks(t, ddRun(t, h, ctDecomposeReq{CardID: "CD-DD-1"}))

	if len(tasks) != 1 || !reflect.DeepEqual(docs.refs, []string{ddRef}) {
		t.Fatalf("want 1 task and one read of %q, got %d tasks and reads %q", ddRef, len(tasks), docs.refs)
	}
}

// TestDocDeliveries_NoDocReaderNamesTheVaultAndIsNotANoDeliveriesError checks the cause that the 500 hides.
func TestDocDeliveries_NoDocReaderNamesTheVaultAndIsNotANoDeliveriesError(t *testing.T) {
	_, err := docDeliveries{}.Deliveries(context.Background(), ddRef)

	if err == nil || !strings.Contains(err.Error(), "vault is not available") {
		t.Fatalf("want an error that names the vault, got %v", err)
	}
	if errors.Is(err, domain.ErrNoDeliveries) {
		t.Fatalf("a missing vault is a fault of the server, not a 422: %v", err)
	}
}
