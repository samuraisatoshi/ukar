package httpapi_test

// CD-GROOMING-DET-DOC-CHECK, task T08: the doc orders of grooming-validate, with the real chain (see kanbanintel_ste_test.go).
//   - Under v2 a doc that is not a spec gets orders at once, with no model call and no gate.
//   - A valid doc leaves the answer, the model calls and the gates as before. The doc is read once.
//   - Under v1 the doc is not read, and the answer does not change.

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// specDoc is a doc that has the shape of a spec: the five headings, a numbered Operation and no code. The problem text
// goes in the section Problem.
func specDoc(problem string) string {
	return "---\ntitle: x\n---\n# Spec\n\n## Problem\n" + problem + "\n\n## Value\nThe card says what it is about.\n\n" +
		"## Operation\n1. Read the card.\n2. Write the code.\n\n## Boundaries\n- One limit.\n\n## Deliveries\n1. Add the code.\n"
}

// countingDocs counts the reads of the doc.
type countingDocs struct {
	inner kbapp.DocTextReader
	calls int
}

func (c *countingDocs) ReadDocText(ctx context.Context, ref string) (string, bool, error) {
	c.calls++
	return c.inner.ReadDocText(ctx, ref)
}

func missingSection(name string) string {
	return "The doc has no section " + name + ": add a heading with that name."
}

func TestDocWiring_V2OrdersADocThatIsNotASpecAtOnceWithNoModelCall(t *testing.T) {
	docs := docsWith(t, map[string]string{steDocRef: "---\ntitle: x\n---\n## Spec\n\nThe card says what it is about.\n"})
	got := steRun(t, insufficientCase(nil), true, docs)
	var want []string
	for _, name := range kanban.DocRequiredHeadings {
		want = append(want, missingSection(name))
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

// A big doc, a short Operation and a code block: the orders come in the fixed order of the rules.
func TestDocWiring_V2GivesTheSizeTheStepsAndTheCodeOrdersInTheirFixedOrder(t *testing.T) {
	before := strings.Replace(specDoc("The card says what it is about."), "1. Read the card.\n2. Write the code.\n", "1. Read the card.\n", 1)
	base := before + "```\ncode\n```\n"
	doc := base + strings.Repeat("x", 7000-utf8.RuneCountInString(base))
	got := steRun(t, insufficientCase(nil), true, docsWith(t, map[string]string{steDocRef: doc}))
	want := []string{
		"The doc has 7,000 characters, over the limit of 6,000: split the card into an epic.",
		"The section Operation has 1 numbered steps, under the minimum of 2: write the steps as a numbered list.",
		"The doc has a fenced code block at line " + itoa(strings.Count(before, "\n")+1) + ": remove it, because the spec has no code.",
	}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q\nwant %q", orders, want)
	}
	assertBlockedAtOnce(t, got)
}

func itoa(n int) string {
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	return itoa(n/10) + digits[n%10:n%10+1]
}

// The shape orders come first, then the sufficiency orders, then the doc orders, then the STE orders.
func TestDocWiring_V2PutsTheDocOrdersBetweenTheSufficiencyAndTheSTEOrders(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) {
		c.Description = "Short"
		c.Criteria = []kanban.Criterion{{Description: "first criterion"}, {Description: "second criterion"}, {Description: strings.Repeat("d", 401)}}
	})
	doc := strings.Replace(specDoc(steSentence(30)), "## Value\nThe card says what it is about.\n\n", "", 1)
	got := steRun(t, c, true, docsWith(t, map[string]string{steDocRef: doc}))
	want := []string{
		"Criterion 3 is 401 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
		orderShortD,
		missingSection("Value"),
		steShorten("Doc "+steDocRef, 30, 25),
	}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q\nwant %q", orders, want)
	}
}

// A valid doc changes nothing: the body, the model calls, the gates and the metadata are the ones of a handler that has
// no doc reader. The doc is read once.
func TestDocWiring_V2OfAValidDocGivesTheSameAnswerAsNoDocCheck(t *testing.T) {
	c := insufficientCase(nil)
	// The one delivery of specDoc has its cardtask: with no match the delivery notes would add advisory notes.
	c.tasks = []cardtaskdomain.CardTask{taskOf("TA", "Add the code.", cardtaskdomain.StatusReady)}
	docs := &countingDocs{inner: docsWith(t, map[string]string{steDocRef: specDoc("The card says what it is about.")})}
	got := steRun(t, c, true, docs)
	want := steRun(t, c, true, nil)
	if want.ModelCalls == 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("a valid doc changed the answer (model calls %d, want > 0):\n got  %+v\n want %+v", want.ModelCalls, got, want)
	}
	if docs.calls != 1 {
		t.Fatalf("the doc was read %d times, want 1", docs.calls)
	}
}

// Under v1 the doc is not read and the answer is the one of a handler that has no policy source and no doc reader.
func TestDocWiring_V1DoesNotReadTheDocAndV2ReadsItOnce(t *testing.T) {
	docs := &countingDocs{inner: docsWith(t, map[string]string{steDocRef: "Not a spec.\n"})}
	got := steRun(t, insufficientCase(nil), false, docs)
	if want := runGoldenGrooming(t, insufficientCase(nil), nil); !reflect.DeepEqual(got, want) || docs.calls != 0 {
		t.Fatalf("v1 read the doc %d times or changed the answer:\n got  %+v\n want %+v", docs.calls, got, want)
	}
	steRun(t, insufficientCase(nil), true, docs)
	if docs.calls != 1 {
		t.Fatalf("v2 read the doc %d times, want 1", docs.calls)
	}
}

// A ref that is empty or is not an md path is not read: the sufficiency order is the only order.
func TestDocWiring_ARefThatDoesNotApplyIsNotRead(t *testing.T) {
	for _, ref := range []string{"", "   ", "12-Scope-Docs/x", "12-Scope-Docs/x.txt"} {
		docs := &countingDocs{inner: docsWith(t, nil)}
		got := steRun(t, insufficientCase(func(c *kanban.Card) { c.ScopeDoc = ref }), true, docs)
		if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, []string{orderRef}) || docs.calls != 0 {
			t.Fatalf("ref %q: orders = %q, reads = %d", ref, orders, docs.calls)
		}
	}
}

// A ref with spaces around it is the same ref: the order for a missing doc names it with no spaces.
func TestDocWiring_TheMissingDocOrderNamesTheTrimmedRef(t *testing.T) {
	c := insufficientCase(func(c *kanban.Card) { c.ScopeDoc = "  " + steDocRef + "  " })
	got := steRun(t, c, true, docsWith(t, nil))
	want := []string{"The doc `" + steDocRef + "` does not exist: create it or fix the ref."}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q, want %q", orders, want)
	}
}

// Any failure to read the doc is the same case: a note, no order, no block, and the model path runs.
func TestDocWiring_ADocThatCannotBeReadSkipsTheDocChecksWithANote(t *testing.T) {
	for _, failure := range []error{errors.New("read the doc: disk failure"), context.DeadlineExceeded, os.ErrPermission} {
		got := steRun(t, insufficientCase(nil), true, failingDocs{err: failure})
		if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
			t.Fatalf("%v: a read failure blocked the card (calls %d): %s", failure, got.ModelCalls, got.Body)
		}
		want := "advisory(doc): " + failure.Error() + " - the doc check and the STE check of the doc are skipped"
		if adv := advisoryOf(t, got.Body); !reflect.DeepEqual(adv, []string{want}) {
			t.Fatalf("advisory = %q, want [%q]", adv, want)
		}
	}
}
