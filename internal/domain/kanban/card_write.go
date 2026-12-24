package kanban

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrCardShape is the error of a write that breaks a limit of the card text (CD-GROOMING-DET-WRITE-GUARD).
// The HTTP layer answers it with 422.
var ErrCardShape = errors.New("card text is over a limit")

// CardShapeError is a refused write. Orders has one sentence for each limit that the write breaks. It is the same
// text as the orders of the shape check of grooming-validate: both come from the same functions.
type CardShapeError struct {
	Orders []string
}

// Error gives the reason and the orders, so a caller that reads only the message knows what to do.
func (e *CardShapeError) Error() string {
	return ErrCardShape.Error() + ": " + strings.Join(e.Orders, " ")
}

// Is makes errors.Is(err, ErrCardShape) true.
func (e *CardShapeError) Is(target error) bool { return target == ErrCardShape }

// WriteOrders gives the orders for the text that a write changes, in the fixed order of the shape check: the
// description, each criterion, the count of criteria. Only the part that the write changes is checked.
//   - The description is checked when it differs from the one before: its length, and criteria written as plain text
//     (CD-GROOMING-DET-CARD-SUFFICIENCY).
//   - A criterion is checked when it is new or when its text differs from the one before.
//   - The count of criteria is checked when the write adds criteria. A card that is already over the count is not
//     changed by this check, and a write that removes a criterion or that adds none passes.
//   - After these come the STE orders (ReviewWriteSTE) for the description that the write changes and for each criterion
//     that is new or changed (CD-GROOMING-DET-STE-CHECK).
//
// Lengths are numbers of runes, as in EvaluateCardShape. A card that is already over a limit gets no order for
// text that the write leaves as it was. It is a pure function: no I/O and no model.
func WriteOrders(before, after Card) []string {
	var orders []string
	if after.Description != before.Description {
		if n := utf8.RuneCountInString(after.Description); n > CardDescriptionMaxChars {
			orders = append(orders, descriptionOrder(n))
		}
		if order, found := PlainTextCriteriaOrder(after.Description); found {
			orders = append(orders, order)
		}
	}
	for i, cr := range after.Criteria {
		if i < len(before.Criteria) && before.Criteria[i].Description == cr.Description {
			continue
		}
		if n := utf8.RuneCountInString(cr.Description); n > CardCriterionMaxChars {
			orders = append(orders, criterionOrder(i+1, n))
		}
	}
	if len(after.Criteria) > len(before.Criteria) && len(after.Criteria) > CardMaxCriteria {
		orders = append(orders, criteriaCountOrder(len(after.Criteria)))
	}
	// CD-GROOMING-DET-STE-CHECK: the STE orders come last, from the same function as grooming-validate. The passive
	// voice notes never block a write, so only the orders are taken.
	return append(orders, ReviewWriteSTE(before, after).Orders...)
}

// CheckCardWrite returns a *CardShapeError when the write breaks a limit, and nil when the text is within them.
func CheckCardWrite(before, after Card) error {
	if orders := WriteOrders(before, after); len(orders) > 0 {
		return &CardShapeError{Orders: orders}
	}
	return nil
}
