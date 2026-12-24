package httpapi_test

// CD-GROOMING-DET-DELIVERY-DECOMPOSE, task T03: the delivery notes of grooming-validate, with the real chain (see
// kanbanintel_ste_test.go).
//   - Under v2 a delivery with no active cardtask gets a note, and an active cardtask with no delivery gets a note.
//   - The notes are advisory: they never block the card and they never change the orders.
//   - They need the doc found and the list of cardtasks read. Under v1 they do not exist.

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func taskOf(id, summary string, status cardtaskdomain.TaskStatus) cardtaskdomain.CardTask {
	return cardtaskdomain.CardTask{ID: id, CardID: "CD-GOLDEN-1", Status: status, Contract: cardtaskdomain.TaskContract{CardSummary: summary}}
}

// deliveryDoc is a doc of the shape of a spec whose section Deliveries lists the items.
func deliveryDoc(items ...string) string {
	doc := strings.TrimSuffix(specDoc("The card says what it is about."), "1. Add the code.\n")
	for i, it := range items {
		doc += fmt.Sprintf("%d. %s\n", i+1, it)
	}
	return doc
}

func noTaskNote(n int) string {
	return fmt.Sprintf("Delivery %d has no cardtask: run cardtask_decompose.", n)
}

func noDeliveryNote(id string) string {
	return "The cardtask " + id + " has no delivery in the doc: add the delivery or discard the task."
}

// deliveryNotesOf keeps the delivery notes of the advisory list. The model path adds notes of its own.
func deliveryNotesOf(t *testing.T, body string) []string {
	t.Helper()
	var a struct {
		Advisory []string `json:"advisory"`
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range a.Advisory {
		if strings.HasPrefix(n, "Delivery ") || strings.HasPrefix(n, "The cardtask ") {
			out = append(out, n)
		}
	}
	return out
}

// deliveryRun runs grooming-validate under v2 on the base card with the cardtasks and the doc. A nil list of tasks means
// that the handler has no cardtask repository.
func deliveryRun(t *testing.T, tasks []cardtaskdomain.CardTask, doc string, change func(*kanban.Card)) goldenAnswer {
	t.Helper()
	c := insufficientCase(change)
	c.tasks = tasks
	return steRun(t, c, true, docsWith(t, map[string]string{steDocRef: doc}))
}

func assertNoDeliveryNotes(t *testing.T, got goldenAnswer) {
	t.Helper()
	if notes := deliveryNotesOf(t, got.Body); len(notes) != 0 {
		t.Fatalf("want no delivery note, got %q", notes)
	}
}

// assertNotBlocked checks that the notes did not stop the card: no orders, and the model path ran.
func assertNotBlocked(t *testing.T, got goldenAnswer) {
	t.Helper()
	if _, has := keysOf(t, got.Body)["orders"]; has || got.ModelCalls == 0 {
		t.Fatalf("a note blocked the card or skipped the model (calls %d): %s", got.ModelCalls, got.Body)
	}
}

func TestDeliveryNotes_V2OneNoteForEachDeliveryThatHasNoTask(t *testing.T) {
	doc := deliveryDoc("First delivery.", "Second delivery.", "Third delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TA", "First delivery.", cardtaskdomain.StatusReady),
		taskOf("TB", "Third delivery.", cardtaskdomain.StatusReady),
	}

	got := deliveryRun(t, tasks, doc, nil)

	if notes := deliveryNotesOf(t, got.Body); !reflect.DeepEqual(notes, []string{noTaskNote(2)}) {
		t.Fatalf("notes = %q, want only the note of the delivery 2", notes)
	}
	assertNotBlocked(t, got)
}

func TestDeliveryNotes_V2OneNoteForEachActiveTaskThatHasNoDelivery(t *testing.T) {
	doc := deliveryDoc("First delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TA", "First delivery.", cardtaskdomain.StatusReady),
		taskOf("TC", "Old text.", cardtaskdomain.StatusDoing),
	}

	got := deliveryRun(t, tasks, doc, nil)

	if notes := deliveryNotesOf(t, got.Body); !reflect.DeepEqual(notes, []string{noDeliveryNote("TC")}) {
		t.Fatalf("notes = %q, want only the note of the task TC", notes)
	}
	assertNotBlocked(t, got)
}

// The notes of the deliveries come first, in the order of the doc. The notes of the tasks follow, in the order of the
// tasks. Each note is a short sentence.
func TestDeliveryNotes_V2KeepTheOrderOfTheDocThenTheOrderOfTheTasks(t *testing.T) {
	doc := deliveryDoc("First delivery.", "Second delivery.", "Third delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TX", "Extra one.", cardtaskdomain.StatusReady),
		taskOf("TA", "Second delivery.", cardtaskdomain.StatusReady),
		taskOf("TY", "Extra two.", cardtaskdomain.StatusReady),
	}

	notes := deliveryNotesOf(t, deliveryRun(t, tasks, doc, nil).Body)

	want := []string{noTaskNote(1), noTaskNote(3), noDeliveryNote("TX"), noDeliveryNote("TY")}
	if !reflect.DeepEqual(notes, want) {
		t.Fatalf("notes = %q\nwant %q", notes, want)
	}
	for _, n := range notes {
		if words := len(strings.Fields(n)); words > 20 {
			t.Errorf("the note has %d words, over the limit of 20: %q", words, n)
		}
	}
}

// A discarded task is not active: it covers no delivery and it gets no note.
func TestDeliveryNotes_V2ADiscardedTaskIsNotActive(t *testing.T) {
	doc := deliveryDoc("First delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TA", "First delivery.", cardtaskdomain.StatusDiscarded),
		taskOf("TB", "Gone.", cardtaskdomain.StatusDiscarded),
	}

	got := deliveryRun(t, tasks, doc, nil)

	if notes := deliveryNotesOf(t, got.Body); !reflect.DeepEqual(notes, []string{noTaskNote(1)}) {
		t.Fatalf("notes = %q, want only the note of the delivery 1", notes)
	}
}

// The match ignores the spaces at the ends of the summary and keeps the case.
func TestDeliveryNotes_V2TheMatchIgnoresTheSpacesAtTheEndsAndKeepsTheCase(t *testing.T) {
	doc := deliveryDoc("First delivery.", "Second delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TA", "  First delivery.  ", cardtaskdomain.StatusReady),
		taskOf("TB", "second delivery.", cardtaskdomain.StatusReady),
	}

	notes := deliveryNotesOf(t, deliveryRun(t, tasks, doc, nil).Body)

	if want := []string{noTaskNote(2), noDeliveryNote("TB")}; !reflect.DeepEqual(notes, want) {
		t.Fatalf("notes = %q\nwant %q", notes, want)
	}
}

func TestDeliveryNotes_V2TheTasksThatMatchTheDeliveriesGiveNoNote(t *testing.T) {
	doc := deliveryDoc("First delivery.", "Second delivery.")
	tasks := []cardtaskdomain.CardTask{
		taskOf("TA", "First delivery.", cardtaskdomain.StatusReady),
		taskOf("TB", "Second delivery.", cardtaskdomain.StatusValidated),
	}

	got := deliveryRun(t, tasks, doc, nil)

	assertNoDeliveryNotes(t, got)
	assertNotBlocked(t, got)
}

// The notes do not change the orders: a card with an order and with notes is blocked by the order alone, and the notes
// go with it.
func TestDeliveryNotes_V2GoWithTheOrdersAndDoNotChangeThem(t *testing.T) {
	doc := deliveryDoc("First delivery.")
	tasks := []cardtaskdomain.CardTask{taskOf("TA", "Other text.", cardtaskdomain.StatusReady)}

	got := deliveryRun(t, tasks, doc, func(c *kanban.Card) { c.Description = "Short" })

	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, []string{orderShortD}) {
		t.Fatalf("orders = %q, want only the short description order", orders)
	}
	assertBlockedAtOnce(t, got)
	if notes, want := deliveryNotesOf(t, got.Body), []string{noTaskNote(1), noDeliveryNote("TA")}; !reflect.DeepEqual(notes, want) {
		t.Fatalf("notes = %q\nwant %q", notes, want)
	}
}

// A card with no cardtask is blocked with the suggestion to decompose. Each delivery still gets its note.
func TestDeliveryNotes_V2ACardWithNoTaskGetsOneNoteForEachDelivery(t *testing.T) {
	doc := deliveryDoc("First delivery.", "Second delivery.")

	got := deliveryRun(t, []cardtaskdomain.CardTask{}, doc, nil)

	if !strings.Contains(got.Body, `"suggested_tasks"`) || !strings.Contains(got.Body, `"blocked":true`) {
		t.Fatalf("want the block with the suggestion to decompose: %s", got.Body)
	}
	if notes, want := deliveryNotesOf(t, got.Body), []string{noTaskNote(1), noTaskNote(2)}; !reflect.DeepEqual(notes, want) {
		t.Fatalf("notes = %q\nwant %q", notes, want)
	}
}

// A list with no delivery has its own order. It gives no note, even when cardtasks exist.
func TestDeliveryNotes_V2AnEmptyListGivesTheOrderAndNoNote(t *testing.T) {
	tasks := []cardtaskdomain.CardTask{taskOf("TA", "First delivery.", cardtaskdomain.StatusReady)}

	got := deliveryRun(t, tasks, deliveryDoc(), nil)

	want := []string{"The section Deliveries has no numbered item: write the deliveries as a numbered list."}
	if orders := ordersOf(t, got.Body); !reflect.DeepEqual(orders, want) {
		t.Fatalf("orders = %q, want %q", orders, want)
	}
	assertNoDeliveryNotes(t, got)
}

// The notes need the doc and the list of cardtasks. With one of them missing the notes would be false: there are none.
func TestDeliveryNotes_V2NeedTheDocAndTheListOfTasks(t *testing.T) {
	tasks := []cardtaskdomain.CardTask{taskOf("TA", "Other text.", cardtaskdomain.StatusReady)}
	doc := deliveryDoc("First delivery.")
	cases := []struct {
		name string
		run  func() goldenAnswer
	}{
		{"no cardtask repository", func() goldenAnswer { return deliveryRun(t, nil, doc, nil) }},
		{"the doc does not exist", func() goldenAnswer {
			c := insufficientCase(nil)
			c.tasks = tasks
			return steRun(t, c, true, docsWith(t, nil))
		}},
		{"the doc cannot be read", func() goldenAnswer {
			c := insufficientCase(nil)
			c.tasks = tasks
			return steRun(t, c, true, failingDocs{err: errors.New("read the doc: disk failure")})
		}},
		{"the ref is not a doc", func() goldenAnswer { return deliveryRun(t, tasks, doc, func(c *kanban.Card) { c.ScopeDoc = "" }) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertNoDeliveryNotes(t, tc.run())
		})
	}
}

// Under v1 the doc is not read and the answer is the old one: no note.
func TestDeliveryNotes_V1GivesNoNoteAndTheAnswerDoesNotChange(t *testing.T) {
	c := insufficientCase(nil)
	c.tasks = []cardtaskdomain.CardTask{taskOf("TA", "Other text.", cardtaskdomain.StatusReady)}
	docs := &countingDocs{inner: docsWith(t, map[string]string{steDocRef: deliveryDoc("First delivery.")})}

	got := steRun(t, c, false, docs)

	if want := runGoldenGrooming(t, c, nil); !reflect.DeepEqual(got, want) || docs.calls != 0 {
		t.Fatalf("v1 read the doc %d times or changed the answer:\n got  %+v\n want %+v", docs.calls, got, want)
	}
	assertNoDeliveryNotes(t, got)
}

// The delivery notes add no second read: the doc is read once for all the checks.
func TestDeliveryNotes_V2TheDocIsStillReadOnce(t *testing.T) {
	c := insufficientCase(nil)
	c.tasks = []cardtaskdomain.CardTask{taskOf("TA", "Other text.", cardtaskdomain.StatusReady)}
	docs := &countingDocs{inner: docsWith(t, map[string]string{steDocRef: deliveryDoc("First delivery.")})}

	steRun(t, c, true, docs)

	if docs.calls != 1 {
		t.Fatalf("the doc was read %d times, want 1", docs.calls)
	}
}

// The delivery notes come last in the advisory list: after the passive voice notes of the card text.
func TestDeliveryNotes_V2ComeAfterTheNotesOfTheSTECheck(t *testing.T) {
	tasks := []cardtaskdomain.CardTask{taskOf("TA", "First delivery.", cardtaskdomain.StatusReady)}
	got := deliveryRun(t, tasks, deliveryDoc("First delivery.", "Second delivery."), func(c *kanban.Card) {
		c.Description = "The spec is written by the team and the card links it."
	})

	var a struct {
		Advisory []string `json:"advisory"`
	}
	if err := json.Unmarshal([]byte(got.Body), &a); err != nil {
		t.Fatal(err)
	}
	passive, delivery := -1, -1
	for i, n := range a.Advisory {
		if strings.Contains(n, "The sentence that starts with") && passive < 0 {
			passive = i
		}
		if n == noTaskNote(2) {
			delivery = i
		}
	}
	if passive < 0 || delivery < 0 || passive > delivery {
		t.Fatalf("want the passive voice note before the delivery note, got %q", a.Advisory)
	}
}
