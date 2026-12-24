package httpapi_test

// CD-GROOMING-DET-STE-CHECK, task T02: the STE orders of grooming-validate, with the real chain: the real workspace
// service and policy source, the real vault repository and doc reader, the real handler and the real lint.
//   - Under v2 the description, each criterion and the vault doc get orders, with no model call.
//   - A missing doc gives the order for a missing doc and no STE order. A passive sentence gives a note in advisory and never blocks.
//   - Under v1 the answer does not change, even when a doc reader is set.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

const steDocRef = "12-Scope-Docs/x.md" // the ref of the base card of insufficientCase

// steSentence is a sentence of n words. The word "word" breaks no rule.
func steSentence(n int) string { return strings.TrimSpace(strings.Repeat("word ", n)) + "." }

const steQuote = `"word word word word word"`

func steShorten(label string, words, limit int) string {
	return fmt.Sprintf("%s: Shorten the sentence that starts with %s. It has %d words and the limit is %d.", label, steQuote, words, limit)
}

// policyOf is the real policy source over a real workspace service. A registered workspace is v2. A workspace
// that is stored with no card_policy key is v1.
func policyOf(t *testing.T, v2 bool) workspace.CardPolicySource {
	t.Helper()
	repo := newWiringRepo()
	if v2 {
		if _, err := appworkspace.NewWorkspaceService(repo, nil).Register(context.Background(), wiringWS, "boot", t.TempDir()); err != nil {
			t.Fatal(err)
		}
	} else {
		repo.seedOldWorkspace(t, wiringWS)
	}
	return appworkspace.CardPolicySourceFor(repo)
}

// docsWith is the real doc reader over a real vault directory that holds the files.
func docsWith(t *testing.T, files map[string]string) kbapp.DocTextReader {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := vaultinfra.NewFilesystemVaultRepository(dir)
	if err != nil {
		t.Fatal(err)
	}
	return kbinfra.NewVaultDocTextReader(repo)
}

func steRun(t *testing.T, c goldenCase, v2 bool, docs kbapp.DocTextReader) goldenAnswer {
	t.Helper()
	return runGoldenGrooming(t, c, func(d *httpapi.KanbanIntelDeps) {
		d.CardPolicy = policyOf(t, v2)
		d.DocReader = docs
	})
}

func advisoryOf(t *testing.T, body string) []string {
	t.Helper()
	var a struct {
		Advisory []string `json:"advisory"`
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	// The model path adds notes of its own. Only the notes of the STE check are kept: a note about the doc, and the passive voice notes.
	var out []string
	for _, n := range a.Advisory {
		if strings.HasPrefix(n, "advisory(doc)") || strings.Contains(n, "The sentence that starts with") {
			out = append(out, n)
		}
	}
	return out
}

func assertBlockedAtOnce(t *testing.T, got goldenAnswer) {
	t.Helper()
	if !strings.Contains(got.Body, `"blocked":true`) || !strings.Contains(got.Body, `"groomed":false`) || strings.Contains(got.Body, `"split_required":true`) {
		t.Fatalf("want blocked true, groomed false and no epic: %s", got.Body)
	}
	if got.ModelCalls != 0 || len(got.Gates) != 0 || len(got.Meta) != 0 {
		t.Fatalf("a card with orders made %d model calls, saved %d gates and wrote %d metadata", got.ModelCalls, len(got.Gates), len(got.Meta))
	}
}

// The base card is sufficient and its text is clean: under v2 it has no order and the model path runs.
func TestSTEWiring_V2OfACleanCardWithACleanDocRunsTheModelPath(t *testing.T) {
	docs := docsWith(t, map[string]string{steDocRef: specDoc("The card says what it is about.")})
	got := steRun(t, insufficientCase(nil), true, docs)
	if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
		t.Fatalf("a clean card has orders or skipped the model (calls %d): %s", got.ModelCalls, got.Body)
	}
}

func TestSTEWiring_V2GivesOrdersForTheDescriptionTheCriterionAndTheDocWithNoModelCall(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.Description = steSentence(26)
		c.Criteria = []kanban.Criterion{{Description: "first criterion"}, {Description: steSentence(21)}}
	})
	docs := docsWith(t, map[string]string{steDocRef: specDoc(steSentence(30))})
	got := steRun(t, c, true, docs)
	want := []string{
		steShorten("Description", 26, 25),
		steShorten("Criterion 2", 21, 20),
		steShorten("Doc "+steDocRef, 30, 25),
	}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q\nwant %q", orders, want)
	}
	assertBlockedAtOnce(t, got)
	for _, k := range []string{"orders", "shape", "split_required"} {
		if _, has := keysOf(t, got.Body)[k]; !has {
			t.Fatalf("the answer has no field %q: %s", k, got.Body)
		}
	}
}

// The shape orders come first, then the sufficiency orders, then the STE orders.
func TestSTEWiring_V2PutsTheSTEOrdersAfterTheShapeAndTheSufficiencyOrders(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.ScopeDoc = ""
		c.Criteria = []kanban.Criterion{{Description: "first criterion"}, {Description: "second criterion"}, {Description: strings.Repeat("d", 401)}}
		c.Description = steSentence(26)
	})
	got := steRun(t, c, true, docsWith(t, nil))
	want := []string{
		"Criterion 3 is 401 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
		orderRef,
		steShorten("Description", 26, 25),
	}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q\nwant %q", orders, want)
	}
}

// A missing doc gives no STE order. It gets the order for a missing doc (CD-GROOMING-DET-DOC-CHECK).
func TestSTEWiring_AMissingDocGivesNoSTEOrder(t *testing.T) {
	got := steRun(t, insufficientCase(nil), true, docsWith(t, nil))
	want := []string{"The doc `" + steDocRef + "` does not exist: create it or fix the ref."}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) || len(advisoryOf(t, got.Body)) != 0 {
		t.Fatalf("orders = %q, want %q, and no advisory", orders, want)
	}
	assertBlockedAtOnce(t, got)
}

// A ref with spaces around it is the same ref: sufficiency trims it, so the doc check trims it too.
func TestSTEWiring_ARefWithSpacesAroundItIsTrimmed(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.ScopeDoc = "  " + steDocRef + "  " })
	got := steRun(t, c, true, docsWith(t, map[string]string{steDocRef: specDoc(steSentence(30))}))
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, []string{steShorten("Doc "+steDocRef, 30, 25)}) {
		t.Fatalf("orders = %q", orders)
	}
}

// With no doc reader the doc is not checked, and the text of the card is.
func TestSTEWiring_NoDocReaderChecksOnlyTheCardText(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.Description = steSentence(26) })
	got := steRun(t, c, true, nil)
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, []string{steShorten("Description", 26, 25)}) {
		t.Fatalf("orders = %q", orders)
	}
}

// A text in Portuguese gets the order under v2.
func TestSTEWiring_V2OrdersATextInPortuguese(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.Criteria = []kanban.Criterion{{Description: "first criterion"}, {Description: "O sistema não aceita a saída sem saldo."}}
	})
	got := steRun(t, c, true, nil)
	want := []string{`Criterion 2: Write the sentence that starts with "O sistema não aceita a" in English.`}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q, want %q", orders, want)
	}
	assertBlockedAtOnce(t, got)
}

// A doc gets at most 5 orders, then one order with the count of the others.
func TestSTEWiring_ADocGetsAtMostFiveOrdersAndACount(t *testing.T) {
	docs := docsWith(t, map[string]string{steDocRef: specDoc(strings.Repeat(steSentence(30)+"\n\n", 8))})
	orders := ordersOf(t, steRun(t, insufficientCase(nil), true, docs).Body)
	if len(orders) != 6 || !strings.HasPrefix(orders[0], "Doc "+steDocRef+": Shorten") ||
		orders[5] != "Doc "+steDocRef+": The check does not show 3 more items for this text: fix these first, then run it again." {
		t.Fatalf("orders = %q", orders)
	}
}

// The passive voice is a note in advisory. It never blocks, and the model path runs.
func TestSTEWiring_PassiveVoiceIsAnAdvisoryNoteAndNeverBlocks(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.Description = "The spec is written by the team and the card links it." })
	got := steRun(t, c, true, docsWith(t, map[string]string{steDocRef: specDoc("The card is ready.")}))
	if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
		t.Fatalf("a passive sentence blocked the card (calls %d): %s", got.ModelCalls, got.Body)
	}
	want := `Description: The sentence that starts with "The spec is written by" may be passive: write it in the active voice.`
	found := false
	for _, a := range advisoryOf(t, got.Body) {
		found = found || a == want
	}
	if !found {
		t.Fatalf("advisory = %q, want the note %q", advisoryOf(t, got.Body), want)
	}
}

// A card that has orders and a passive sentence gets both in the same answer: the orders, and the note in advisory.
func TestSTEWiring_ABlockedAnswerCarriesTheNotes(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.Description = steSentence(26) + " The spec is written by the team."
	})
	got := steRun(t, c, true, nil)
	assertBlockedAtOnce(t, got)
	adv := advisoryOf(t, got.Body)
	if len(adv) != 1 || !strings.HasPrefix(adv[0], "Description: The sentence that starts with") {
		t.Fatalf("advisory = %q", adv)
	}
}

// A passive sentence in the doc is a note too, and the label names the doc.
func TestSTEWiring_APassiveSentenceInTheDocIsANoteWithTheDocLabel(t *testing.T) {
	got := steRun(t, insufficientCase(nil), true, docsWith(t, map[string]string{steDocRef: specDoc("The spec is written by the team.")}))
	want := `Doc ` + steDocRef + `: The sentence that starts with "The spec is written by" may be passive: write it in the active voice.`
	if adv := advisoryOf(t, got.Body); !reflect.DeepEqual(adv, []string{want}) || got.ModelCalls == 0 {
		t.Fatalf("advisory = %q, want [%q] and the model path (calls %d)", adv, want, got.ModelCalls)
	}
}

// The answer for a card with no cardtasks is also an answer of the card: it carries the notes.
func TestSTEWiring_TheAnswerForACardWithNoCardtasksCarriesTheNotes(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.Description = "The spec is written by the team and the card links it." })
	c.tasks = []cardtaskdomain.CardTask{}
	got := steRun(t, c, true, nil)
	if !strings.Contains(got.Body, "decompose_card_tasks") || got.ModelCalls != 0 {
		t.Fatalf("want the decompose answer with no model call (calls %d): %s", got.ModelCalls, got.Body)
	}
	if adv := advisoryOf(t, got.Body); len(adv) != 1 || !strings.HasPrefix(adv[0], "Description: The sentence that starts with") {
		t.Fatalf("advisory = %q", adv)
	}
}

type failingDocs struct{ err error }

func (f failingDocs) ReadDocText(context.Context, string) (string, bool, error) {
	return "", false, f.err
}

// A doc that cannot be read is an advisory note, never a block and never an order.
func TestSTEWiring_ADocThatCannotBeReadIsAnAdvisoryNote(t *testing.T) {
	got := steRun(t, insufficientCase(nil), true, failingDocs{err: errors.New("read the doc: disk failure")})
	if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
		t.Fatalf("a doc error blocked the card (calls %d): %s", got.ModelCalls, got.Body)
	}
	if adv := advisoryOf(t, got.Body); len(adv) != 1 || !strings.Contains(adv[0], "advisory(doc): read the doc: disk failure") {
		t.Fatalf("advisory = %q", adv)
	}
}

// A ref that does not end in .md is not read: the sufficiency order names it.
func TestSTEWiring_ARefThatIsNotAnMdPathIsNotRead(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.ScopeDoc = "12-Scope-Docs/x.txt" })
	got := steRun(t, c, true, failingDocs{err: errors.New("must not be called")})
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, []string{orderRef}) || len(advisoryOf(t, got.Body)) != 0 {
		t.Fatalf("orders = %q, advisory = %q", orders, advisoryOf(t, got.Body))
	}
}

// Under v1 nothing changes: a card with long sentences, text in Portuguese and a doc that breaks every rule gets the
// same answer, byte for byte, as a handler that has no policy source and no doc reader.
func TestSTEWiring_V1AnswerDoesNotChange(t *testing.T) {
	bad := steSentence(40) + " It doesn't read etc. Não aceita saída. The spec is written by the team."
	docs := docsWith(t, map[string]string{steDocRef: strings.Repeat(bad+"\n\n", 8)})
	cases := []goldenCase{
		insufficientCase(func(c *kanban.Card) {
			c.Description = bad
			c.Criteria = []kanban.Criterion{{Description: bad}, {Description: bad}}
		}),
		insufficientCase(nil),
	}
	for _, c := range cases {
		want := runGoldenGrooming(t, c, nil)
		got := steRun(t, c, false, docs)
		if want.ModelCalls == 0 || !reflect.DeepEqual(got, want) {
			t.Fatalf("v1 changed the answer (model calls %d, want > 0):\n got  %+v\n want %+v", want.ModelCalls, got, want)
		}
		if _, has := keysOf(t, got.Body)["orders"]; has {
			t.Fatalf("v1 has orders: %s", got.Body)
		}
		if adv := advisoryOf(t, got.Body); len(adv) != 0 {
			for _, a := range adv {
				if strings.Contains(a, "The sentence that starts with") || strings.Contains(a, "advisory(doc)") {
					t.Fatalf("v1 has a STE note: %q", adv)
				}
			}
		}
	}
}
