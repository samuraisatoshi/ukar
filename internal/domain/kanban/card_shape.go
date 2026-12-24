package kanban

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Card shape limits (CD-GROOMING-CARD-SHAPE-ORDERS, CD-GROOMING-DET-BRIEF-ORDERS).
// A card holds a brief description, a ref to the vault doc and a list of criteria. The spec lives in the vault doc.
// The limits are fixed constants: a change of a limit is a code change.
const (
	// CardDescriptionMaxChars is the most runes in the description.
	CardDescriptionMaxChars = 1000
	// CardCriterionMaxChars is the most runes in one acceptance criterion.
	CardCriterionMaxChars = 400
	// CardMaxCriteria is the most acceptance criteria on a card.
	CardMaxCriteria = 6
	// CardMaxTasks is the most cardtasks of a card that are not discarded.
	CardMaxTasks = 4
)

// epicOrder is the action that the orders about the count of criteria and cardtasks ask for.
const epicOrder = "split the card into an epic, one concern for each card."

// CardShape is the size of a card next to the limits. The field names are the JSON of the answer of
// grooming-validate. All eight fields are numbers: Criteria and Tasks are counts, not lists.
type CardShape struct {
	DescriptionChars      int `json:"description_chars"`
	LongestCriterionChars int `json:"longest_criterion_chars"`
	Criteria              int `json:"criteria"`
	Tasks                 int `json:"tasks"`
	MaxDescriptionChars   int `json:"max_description_chars"`
	MaxCriterionChars     int `json:"max_criterion_chars"`
	MaxCriteria           int `json:"max_criteria"`
	MaxTasks              int `json:"max_tasks"`
}

// CardShapeVerdict is the result of the shape check.
type CardShapeVerdict struct {
	Shape CardShape
	// Orders has one sentence of at most 20 words for each limit that is over, in this order: the description, each
	// criterion in list order, the count of criteria, the count of cardtasks.
	Orders []string
	// SplitRequired is true when the count of criteria or of cardtasks is over its limit: the card is an epic.
	SplitRequired bool
}

// HasOrders reports that the card breaks a limit.
func (v CardShapeVerdict) HasOrders() bool { return len(v.Orders) > 0 }

// EvaluateCardShape checks the size of a card against the limits, with no I/O and no model: the same card and
// the same task count always give the same verdict. activeTasks is the number of cardtasks of the card that
// are not discarded. Lengths are numbers of runes.
func EvaluateCardShape(c Card, activeTasks int) CardShapeVerdict {
	desc := utf8.RuneCountInString(c.Description)
	lens := make([]int, len(c.Criteria))
	longest := 0
	for i, cr := range c.Criteria {
		lens[i] = utf8.RuneCountInString(cr.Description)
		if lens[i] > longest {
			longest = lens[i]
		}
	}
	v := CardShapeVerdict{Shape: CardShape{
		DescriptionChars: desc, LongestCriterionChars: longest, Criteria: len(c.Criteria), Tasks: activeTasks,
		MaxDescriptionChars: CardDescriptionMaxChars, MaxCriterionChars: CardCriterionMaxChars,
		MaxCriteria: CardMaxCriteria, MaxTasks: CardMaxTasks,
	}}
	if desc > CardDescriptionMaxChars {
		v.Orders = append(v.Orders, descriptionOrder(desc))
	}
	for i, n := range lens {
		if n > CardCriterionMaxChars {
			v.Orders = append(v.Orders, criterionOrder(i+1, n))
		}
	}
	if len(c.Criteria) > CardMaxCriteria {
		v.Orders = append(v.Orders, criteriaCountOrder(len(c.Criteria)))
		v.SplitRequired = true
	}
	if activeTasks > CardMaxTasks {
		v.Orders = append(v.Orders, fmt.Sprintf("Cardtasks are %d, over the limit of %d: %s", activeTasks, CardMaxTasks, epicOrder))
		v.SplitRequired = true
	}
	return v
}

// descriptionOrder, criterionOrder and criteriaCountOrder are the only places of the order texts. The shape check of
// grooming-validate and the write check of the card tools (WriteOrders) both use them, so the texts cannot differ.
func descriptionOrder(chars int) string {
	return fmt.Sprintf("Description is %s characters, over the limit of %s: move the spec to a vault doc and link it.",
		groupThousands(chars), groupThousands(CardDescriptionMaxChars))
}

// criterionOrder is the order for criterion number num (counted from 1) that has chars characters.
func criterionOrder(num, chars int) string {
	return fmt.Sprintf("Criterion %d is %s characters, over the limit of %d: shorten it, and move the detail to the vault doc.",
		num, groupThousands(chars), CardCriterionMaxChars)
}

func criteriaCountOrder(count int) string {
	return fmt.Sprintf("Criteria are %d, over the limit of %d: %s", count, CardMaxCriteria, epicOrder)
}

// CardShapeRule is the rule that the groom steps of NextStep and docs/agent-rules teach. It is built from the
// constants, so the text cannot differ from the limits. Each sentence has at most 20 words.
func CardShapeRule() string {
	return fmt.Sprintf("Keep the card description within %s characters, each criterion within %d, with at most %d criteria and %d cardtasks. "+
		"Put the spec in a vault doc. A bigger spec is an epic: split it.",
		groupThousands(CardDescriptionMaxChars), CardCriterionMaxChars, CardMaxCriteria, CardMaxTasks)
}

// TeachesCardShape reports whether the action is a groom step: the steps that teach the card shape rule.
func (a Action) TeachesCardShape() bool {
	return a.Intent == "groom" || a.Intent == "grooming-validate"
}

// WithCardShapeRule returns the action with the card shape rule added to the description of a groom step. Any
// other step comes back as it is. Only a workspace on card policy v2 gets this text (EP-GROOMING-DETERMINISM).
func (a Action) WithCardShapeRule() Action {
	if a.TeachesCardShape() {
		a.Description += " " + CardShapeRule()
	}
	return a
}

// groupThousands writes a number with a comma for each group of three digits, such as 9,800.
func groupThousands(n int) string {
	s := strconv.Itoa(n)
	if n < 1000 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
	}
	for i := pre; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
