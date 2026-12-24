package kanban

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// CardMinDescriptionChars is the least number of characters (runes) in a description that says what the card is about
// (CD-GROOMING-DET-CARD-SUFFICIENCY).
const CardMinDescriptionChars = 40

// ErrCardInsufficient is the error of a card that does not say what it is about, where its docs are, or that keeps its
// criteria as plain text. The HTTP layer answers it with 422.
var ErrCardInsufficient = errors.New("card is not sufficient")

// CardSufficiencyError holds the orders for a card that is not sufficient. Each order names one missing item.
type CardSufficiencyError struct {
	Orders []string
}

// Error gives the reason and the orders, so a caller that reads only the message knows what to do.
func (e *CardSufficiencyError) Error() string {
	return ErrCardInsufficient.Error() + ": " + strings.Join(e.Orders, " ")
}

// Is makes errors.Is(err, ErrCardInsufficient) true.
func (e *CardSufficiencyError) Is(target error) bool { return target == ErrCardInsufficient }

// The fixed patterns of acceptance criteria that are written as plain text in the description. A criterion belongs in
// the criteria list, where each one has a flag Met. There are three patterns, and no model decides:
//   - a line that is a heading "Acceptance criteria" or "Critérios de aceite" (a markdown heading, a bold line, or a
//     line with a colon);
//   - a line of a checkbox list;
//   - a line that starts with AC and a number.
var (
	plainHeadingPattern = regexp.MustCompile(`(?im)^[ \t]{0,3}(?:#{1,6}[ \t]*)?(?:\*\*|__)?[ \t]*(?:acceptance criteria|crit[eé]rios?[ \t]+de[ \t]+aceit(?:e|o|os|a[cç][aã]o))(?:\*\*|__)?[ \t]*(?::.*)?$`)
	plainCheckboxLine   = regexp.MustCompile(`(?m)^[ \t]*[-*+][ \t]+\[[ xX]\]`)
	plainACNumberLine   = regexp.MustCompile(`(?m)^[ \t]*(?:[-*+][ \t]+)?AC[ \t-]?[0-9]+\b`)
)

// plainTextCriteriaOrder is the order for a description that holds acceptance criteria as plain text. It has 14 words.
const plainTextCriteriaOrder = "The description holds acceptance criteria as plain text: move them to the criteria list."

// PlainTextCriteriaOrder reports whether a description holds acceptance criteria as plain text, and gives the order.
// It is a pure function with fixed patterns: no I/O and no model.
func PlainTextCriteriaOrder(description string) (string, bool) {
	if plainHeadingPattern.MatchString(description) || plainCheckboxLine.MatchString(description) || plainACNumberLine.MatchString(description) {
		return plainTextCriteriaOrder, true
	}
	return "", false
}

// SufficiencyOrders gives one order for each item that a card is missing, in this fixed order: the title, the
// description, the ref to the vault doc, the criteria in the list, and criteria that are written as plain text in the
// description. A card with no order is sufficient. Each order is one sentence of at most 20 words. The description
// has at least CardMinDescriptionChars characters. The ref is a path that ends in .md: nothing replaces it, and the
// old path where a long description replaces the vault doc does not exist here. That the doc exists is checked by the
// doc check (card CD-GROOMING-DET-DOC-CHECK). It is a pure function: no I/O and no model.
func SufficiencyOrders(c Card) []string {
	var orders []string
	if strings.TrimSpace(c.Title) == "" {
		orders = append(orders, "The card has no title: give it a title that says the conclusion first.")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(c.Description)); n < CardMinDescriptionChars {
		orders = append(orders, fmt.Sprintf("The description is too short (%d of %d characters): say what the card is about.", n, CardMinDescriptionChars))
	}
	// An empty ref has no .md ending either, so one test covers both.
	if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(c.ScopeDoc)), ".md") {
		orders = append(orders, "The card has no ref to the vault doc: link a path that ends in .md with kanban_card-scope-doc.")
	}
	if len(c.Criteria) < MinCriteria {
		orders = append(orders, fmt.Sprintf("The criteria list is too short (%d of %d): add them with kanban_card-criteria-add.", len(c.Criteria), MinCriteria))
	}
	if order, found := PlainTextCriteriaOrder(c.Description); found {
		orders = append(orders, order)
	}
	return orders
}

// IsSufficient reports whether the card says what it is about, where its docs are, and keeps its criteria in the list.
func (c Card) IsSufficient() bool { return len(SufficiencyOrders(c)) == 0 }

// CheckCardSufficient returns a *CardSufficiencyError for a card that is not sufficient, and nil for one that is.
func CheckCardSufficient(c Card) error {
	if orders := SufficiencyOrders(c); len(orders) > 0 {
		return &CardSufficiencyError{Orders: orders}
	}
	return nil
}
