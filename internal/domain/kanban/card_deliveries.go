package kanban

import (
	"fmt"
	"strings"
)

// Delivery rules (CD-GROOMING-DET-DELIVERY-DECOMPOSE). The section Deliveries of the vault doc is a numbered list. Each
// item is one delivery, and each cardtask of the card is one delivery. The definitions are in
// 11-Domain-Reference/CD-GROOMING-DET-DELIVERY-DECOMPOSE-spec.md. A change of the limit is a code change.
const (
	// DocMaxDeliveries is the most items in the section Deliveries.
	DocMaxDeliveries     = 4
	docDeliveriesHeading = "Deliveries"
)

// DocDeliveries returns the deliveries of the doc: the text of each numbered item of the section Deliveries, in the
// order of the doc. A line that follows an item continues it, when the line is not blank and not numbered. It returns
// nil when the doc has no such section, or when the section has no item with text. It is a pure function.
func DocDeliveries(text string) []string {
	items, _ := scanDoc(text).deliveries()
	return items
}

// DeliveryTask is a cardtask as the delivery notes see it: its id and its card summary. The caller passes the active
// tasks only: the tasks that are not discarded.
type DeliveryTask struct {
	ID      string
	Summary string
}

// DeliveryNotes compares the deliveries of the doc with the active cardtasks of the card. A task matches a delivery when
// its summary equals the text of the delivery, ignoring the spaces at the ends and keeping the case. It gives one note
// for each delivery with no task, in the order of the doc, then one note for each task with no delivery, in the order
// of the tasks. It gives no note when the list has no delivery. A note is advisory and never blocks the card. It is a
// pure function.
func DeliveryNotes(deliveries []string, tasks []DeliveryTask) []string {
	if len(deliveries) == 0 {
		return nil
	}
	listed := make(map[string]bool, len(deliveries))
	for _, d := range deliveries {
		listed[strings.TrimSpace(d)] = true
	}
	covered := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		covered[strings.TrimSpace(t.Summary)] = true
	}
	var notes []string
	for i, d := range deliveries {
		if !covered[strings.TrimSpace(d)] {
			notes = append(notes, fmt.Sprintf("Delivery %d has no cardtask: run cardtask_decompose.", i+1))
		}
	}
	for _, t := range tasks {
		if !listed[strings.TrimSpace(t.Summary)] {
			notes = append(notes, fmt.Sprintf("The cardtask %s has no delivery in the doc: add the delivery or discard the task.", t.ID))
		}
	}
	return notes
}

// deliveryOrders gives the orders for the list of deliveries: one order for an empty list, or one epic order for a list
// over DocMaxDeliveries. It gives none when the doc has no heading Deliveries: the missing heading has its own order.
func (s docScan) deliveryOrders() []string {
	items, ok := s.deliveries()
	if !ok {
		return nil
	}
	switch n := len(items); {
	case n == 0:
		return []string{"The section Deliveries has no numbered item: write the deliveries as a numbered list."}
	case n > DocMaxDeliveries:
		return []string{fmt.Sprintf("The section Deliveries has %d items, over the limit of %d: split the card into an epic.", n, DocMaxDeliveries)}
	}
	return nil
}

// deliveries returns the text of each numbered item of the section Deliveries. The section runs to the next heading of
// any level. A blank line, a fenced block or the next numbered item ends an item. An item with no text is dropped. ok is
// false when the doc has no heading Deliveries.
func (s docScan) deliveries() (items []string, ok bool) {
	k := s.find(docDeliveriesHeading)
	if k < 0 {
		return nil, false
	}
	cur := -1 // index in all of the item that a text line continues, -1 when there is none
	var all []string
	end := s.sectionEnd(k)
	for i := s.headings[k].line + 1; i < end; i++ {
		line := s.lines[i]
		switch {
		case s.inCode[i] || strings.TrimSpace(line) == "":
			cur = -1
		case isNumberedStep(line):
			all = append(all, itemText(line))
			cur = len(all) - 1
		case cur >= 0:
			all[cur] = strings.TrimSpace(all[cur] + " " + strings.TrimSpace(line))
		}
	}
	for _, t := range all {
		if t != "" {
			items = append(items, t)
		}
	}
	return items, true
}

// itemText returns the text of a numbered item line, without the spaces, the digits and the dot or the bracket. The
// line must pass isNumberedStep.
func itemText(line string) string {
	t := strings.TrimLeft(line, " \t")
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	return strings.TrimSpace(t[i+1:])
}
