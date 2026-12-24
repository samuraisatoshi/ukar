package kanban_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// CD-GROOMING-DET-DELIVERY-DECOMPOSE, task T01: the list of deliveries of the vault doc, the orders for the list and the
// notes that compare it with the cardtasks. The helpers of the doc check are in card_doc_test.go.

const noDeliveryOrder = "The section Deliveries has no numbered item: write the deliveries as a numbered list."

func tooManyDeliveriesOrder(n int) string {
	return fmt.Sprintf("The section Deliveries has %d items, over the limit of 4: split the card into an epic.", n)
}

// docWithDeliveries is a valid doc whose section Deliveries has the body.
func docWithDeliveries(body string) string {
	return docWithout("Deliveries") + "## Deliveries\n" + body
}

// numberedItems is n numbered items: "1. Item 1." and so on.
func numberedItems(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%d. Item %d.\n", i, i)
	}
	return b.String()
}

func sameStrings(got, want []string) bool {
	return (len(got) == 0 && len(want) == 0) || reflect.DeepEqual(got, want)
}

func TestDocDeliveries(t *testing.T) {
	t.Parallel()
	frontmatterOnly := "---\n## Deliveries\n1. In frontmatter.\n---\n# Title\n\n" + docParts["Problem"] + docParts["Value"] +
		docParts["Operation"] + docParts["Boundaries"]
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"one item", docWithout(), []string{"Add the code."}},
		{"four items in the order of the doc", docWithDeliveries(numberedItems(4)), []string{"Item 1.", "Item 2.", "Item 3.", "Item 4."}},
		{"a bracket after the number", docWithDeliveries("1) First.\n2) Second.\n"), []string{"First.", "Second."}},
		{"spaces and a tab before the number", docWithDeliveries("  1. First.\n\t2. Second.\n"), []string{"First.", "Second."}},
		{"a tab after the marker", docWithDeliveries("1.\tFirst.\n"), []string{"First."}},
		{"the numbers are not counted", docWithDeliveries("7. Seven.\n7. Again.\n"), []string{"Seven.", "Again."}},
		{"two digits", docWithDeliveries("10. Ten.\n"), []string{"Ten."}},
		{"a continuation line joins with one space", docWithDeliveries("1. First line\n   second line\n  third line.\n2. Next.\n"),
			[]string{"First line second line third line.", "Next."}},
		{"a blank line ends the item", docWithDeliveries("1. First.\n\nnot part of it.\n2. Second.\n"), []string{"First.", "Second."}},
		{"a bullet after an item continues it", docWithDeliveries("1. First.\n- sub\n"), []string{"First. - sub"}},
		{"a text before the first item is no delivery", docWithDeliveries("Intro text.\n1. First.\n"), []string{"First."}},
		{"the next heading ends the section", docWithDeliveries("1. First.\n\n## After\n2. Not a delivery.\n"), []string{"First."}},
		{"a deeper heading ends the section too", docWithDeliveries("1. First.\n### Detail\n2. Not a delivery.\n"), []string{"First."}},
		{"an item in a fenced block is no delivery", docWithDeliveries("1. First.\n\n```\n2. In code.\n```\n3. Third.\n"), []string{"First.", "Third."}},
		{"a fence ends the item", docWithDeliveries("1. First.\n```\ncode\n```\nafter the fence.\n"), []string{"First."}},
		{"a tilde fence", docWithDeliveries("~~~\n1. In code.\n~~~\n2. Second.\n"), []string{"Second."}},
		{"a fence that never closes runs to the end", docWithDeliveries("1. First.\n```\n2. In code.\n"), []string{"First."}},
		{"an item with no text is dropped", docWithDeliveries("1. \n2. Second.\n"), []string{"Second."}},
		{"an empty item that a line continues has that text", docWithDeliveries("1. \ncontinued text.\n"), []string{"continued text."}},
		{"the inner spaces stay", docWithDeliveries("1. A  b.\n"), []string{"A  b."}},
		{"letters with accents stay", docWithDeliveries("1. Add the função.\n"), []string{"Add the função."}},
		{"no section", docWithout("Deliveries"), nil},
		{"an empty doc", "", nil},
		{"a section with no item", docWithDeliveries("Only text.\n"), nil},
		{"the heading in capital letters", strings.Replace(docWithout(), "## Deliveries", "## DELIVERIES", 1), []string{"Add the code."}},
		{"the heading at level 6", strings.Replace(docWithout(), "## Deliveries", "###### Deliveries", 1), []string{"Add the code."}},
		{"the first heading with the name counts", docWithDeliveries("1. First.\n\n## Deliveries\n2. Second.\n"), []string{"First."}},
		{"the frontmatter is not read", frontmatterOnly, nil},
		{"CRLF line ends", strings.ReplaceAll(docWithDeliveries("1. First line\n  second line.\n2. Next.\n"), "\n", "\r\n"),
			[]string{"First line second line.", "Next."}},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := kanban.DocDeliveries(tc.doc); !sameStrings(got, tc.want) {
				t.Fatalf("deliveries = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDocShapeOrders_DeliveriesList(t *testing.T) {
	t.Parallel()
	fencedSix := docWithDeliveries("1. Real.\n```\n" + numberedItems(6) + "```\n")
	fencePrefix := docWithout("Deliveries") + "## Deliveries\n1. Real.\n"
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"an empty section", docWithDeliveries(""), []string{noDeliveryOrder}},
		{"a section with only text", docWithDeliveries("Only text.\n"), []string{noDeliveryOrder}},
		{"bullets are no numbered items", docWithDeliveries("- one\n- two\n"), []string{noDeliveryOrder}},
		{"items with no text", docWithDeliveries("1. \n2. \n"), []string{noDeliveryOrder}},
		{"one item", docWithDeliveries(numberedItems(1)), nil},
		{"four items are at the limit", docWithDeliveries(numberedItems(4)), nil},
		{"five items are over the limit", docWithDeliveries(numberedItems(5)), []string{tooManyDeliveriesOrder(5)}},
		{"twelve items", docWithDeliveries(numberedItems(12)), []string{tooManyDeliveriesOrder(12)}},
		{"items with no text do not count", docWithDeliveries(numberedItems(4) + "5. \n6. \n"), nil},
		{"items in a fenced block do not count", fencedSix, []string{fenceOrder(lineAfter(fencePrefix))}},
		{"no heading gives only the heading order", docWithout("Deliveries"), []string{missingHeading("Deliveries")}},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireOrders(t, kanban.DocShapeOrders(docRef, tc.doc, true), tc.want)
		})
	}
}

// The order for the list comes after the other orders of the doc check, whatever the other orders are.
func TestDocShapeOrders_DeliveriesOrderComesLast(t *testing.T) {
	t.Parallel()
	beforeFence := docHead + docParts["Problem"] + "## Operation\n1. Only one.\n\n" + docParts["Boundaries"] + "## Deliveries\n" + numberedItems(5)
	doc := padTo(t, beforeFence+"```\ncode\n```\n", 7000)
	want := []string{
		sizeOrder("7,000"),
		missingHeading("Value"),
		stepsOrder(1),
		fenceOrder(lineAfter(beforeFence)),
		tooManyDeliveriesOrder(5),
	}
	requireOrders(t, kanban.DocShapeOrders(docRef, doc, true), want)
}

func TestDocShapeOrders_DeliveriesOrdersAreShortSentences(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{docWithDeliveries(""), docWithDeliveries(numberedItems(5)), docWithDeliveries(numberedItems(12))} {
		got := kanban.DocShapeOrders(docRef, doc, true)
		if len(got) != 1 {
			t.Fatalf("orders = %q, want 1", got)
		}
		order := got[0]
		if n := ste.CountWords(order); n > 20 {
			t.Errorf("order has %d words, over 20: %q", n, order)
		}
		if r := ste.LintStrict(order, 20); !r.OK() || len(r.Notes) > 0 || len(r.Sentences) != 1 {
			t.Errorf("order does not pass the strict lint as one sentence: %q", order)
		}
	}
}

func task(id, summary string) kanban.DeliveryTask {
	return kanban.DeliveryTask{ID: id, Summary: summary}
}

func noTaskNote(position int) string {
	return fmt.Sprintf("Delivery %d has no cardtask: run cardtask_decompose.", position)
}

func noDeliveryNote(id string) string {
	return fmt.Sprintf("The cardtask %s has no delivery in the doc: add the delivery or discard the task.", id)
}

func TestDeliveryNotes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		deliveries []string
		tasks      []kanban.DeliveryTask
		want       []string
	}{
		{"every delivery has a task and every task has a delivery", []string{"A.", "B."}, []kanban.DeliveryTask{task("T1", "A."), task("T2", "B.")}, nil},
		{"the order of the tasks does not matter", []string{"A.", "B."}, []kanban.DeliveryTask{task("T2", "B."), task("T1", "A.")}, nil},
		{"no delivery gives no note, with tasks", []string{}, []kanban.DeliveryTask{task("T1", "A.")}, nil},
		{"no delivery and no task", nil, nil, nil},
		{"a delivery with no task, by position", []string{"A.", "B.", "C."}, []kanban.DeliveryTask{task("T1", "A."), task("T3", "C.")},
			[]string{noTaskNote(2)}},
		{"no task at all", []string{"A.", "B."}, nil, []string{noTaskNote(1), noTaskNote(2)}},
		{"a task with no delivery, by id", []string{"A."}, []kanban.DeliveryTask{task("T1", "A."), task("T9", "X.")}, []string{noDeliveryNote("T9")}},
		{"the notes of the deliveries come before the notes of the tasks", []string{"A.", "B."},
			[]kanban.DeliveryTask{task("Z1", "Z."), task("T1", "A.")}, []string{noTaskNote(2), noDeliveryNote("Z1")}},
		{"the notes of the tasks keep the order of the tasks", []string{"A."},
			[]kanban.DeliveryTask{task("T2", "Y."), task("T1", "A."), task("T3", "X.")}, []string{noDeliveryNote("T2"), noDeliveryNote("T3")}},
		{"the spaces at the ends do not count", []string{"  A. "}, []kanban.DeliveryTask{task("T1", " A.  ")}, nil},
		{"the case counts", []string{"a."}, []kanban.DeliveryTask{task("T1", "A.")}, []string{noTaskNote(1), noDeliveryNote("T1")}},
		{"the inner spaces count", []string{"A b."}, []kanban.DeliveryTask{task("T1", "A  b.")}, []string{noTaskNote(1), noDeliveryNote("T1")}},
		{"two tasks with the same summary match the same delivery", []string{"A."}, []kanban.DeliveryTask{task("T1", "A."), task("T2", "A.")}, nil},
		{"one task covers two equal deliveries", []string{"A.", "A."}, []kanban.DeliveryTask{task("T1", "A.")}, nil},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := kanban.DeliveryNotes(tc.deliveries, tc.tasks); !sameStrings(got, tc.want) {
				t.Fatalf("notes = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeliveryNotes_AreShortSentences(t *testing.T) {
	t.Parallel()
	notes := kanban.DeliveryNotes([]string{"A."}, []kanban.DeliveryTask{task("CD-GROOMING-DET-DELIVERY-DECOMPOSE-T09", "X.")})
	notes = append(notes, kanban.DeliveryNotes([]string{"A.", "B."}, nil)...)
	if len(notes) != 4 {
		t.Fatalf("notes = %q, want 4", notes)
	}
	for _, note := range notes {
		if n := ste.CountWords(note); n > 20 {
			t.Errorf("note has %d words, over 20: %q", n, note)
		}
		if r := ste.LintStrict(note, 20); !r.OK() || len(r.Notes) > 0 || len(r.Sentences) != 1 {
			t.Errorf("note does not pass the strict lint as one sentence: %q", note)
		}
	}
}
