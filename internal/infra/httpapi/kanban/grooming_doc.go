package kbhttp

import (
	"context"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// docChecks is what grooming-validate learns from the card and from its vault doc under card policy v2. DocOrders are
// the orders for the shape of the doc (CD-GROOMING-DET-DOC-CHECK). STE has the orders for the text of the card and of
// the doc, and the passive voice notes (CD-GROOMING-DET-STE-CHECK). Notes are about the checks themselves: they go to
// the field advisory.
type docChecks struct {
	DocOrders  []string
	STE        kanban.STEReview
	Notes      []string
	Deliveries []string // the deliveries of the doc (CD-GROOMING-DET-DELIVERY-DECOMPOSE): empty when the doc is not found
}

// reviewDoc runs the checks of the card and of its doc under card policy v2. It calls no model and it reads the doc
// once. A ref that is empty or has no .md ending is not read: the sufficiency orders cover it. A doc that cannot be
// read gives a note and no order: the checks of the doc are skipped. A doc that does not exist gives the order for a
// missing doc and no STE order.
func (h *KanbanIntelHandlers) reviewDoc(ctx context.Context, docs kbapp.DocTextReader, card kanban.Card) docChecks {
	out := docChecks{STE: kanban.ReviewCardSTE(card)}
	ref := strings.TrimSpace(card.ScopeDoc)
	if docs == nil || !kanban.DocRefApplies(ref) {
		return out
	}
	text, found, err := docs.ReadDocText(ctx, ref)
	if err != nil {
		out.Notes = []string{"advisory(doc): " + err.Error() + " - the doc check and the STE check of the doc are skipped"}
		return out
	}
	out.DocOrders = kanban.DocShapeOrders(ref, text, found)
	if found {
		out.Deliveries = kanban.DocDeliveries(text) // the same read gives the deliveries
		doc := kanban.ReviewDocSTE(ref, text)       // the doc review has its labels already
		out.STE.Orders = append(out.STE.Orders, doc.Orders...)
		out.STE.Notes = append(out.STE.Notes, doc.Notes...)
	}
	return out
}

// deliveryTasks returns the active cardtasks as the delivery notes see them: the tasks that are not discarded, each
// with its id and its card summary (CD-GROOMING-DET-DELIVERY-DECOMPOSE).
func deliveryTasks(tasks []cardtaskdomain.CardTask) []kanban.DeliveryTask {
	var out []kanban.DeliveryTask
	for _, t := range tasks {
		if t.Status != cardtaskdomain.StatusDiscarded {
			out = append(out, kanban.DeliveryTask{ID: t.ID, Summary: t.Contract.CardSummary})
		}
	}
	return out
}
