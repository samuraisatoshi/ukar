package kanban

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// The STE check of a card (card CD-GROOMING-DET-STE-CHECK). Design: vault doc
// 11-Domain-Reference/EP-GROOMING-DETERMINISM-design, section Card 8 design.
// Every order is a fixed template. The check is pure: no I/O and no model.
const (
	// CardCriterionWordLimit is the most words in one sentence of a criterion.
	CardCriterionWordLimit = ste.ProcedureLimit
	// CardDescriptionWordLimit is the most words in one sentence of a description.
	CardDescriptionWordLimit = ste.DescriptionLimit
	// STEMaxOrdersPerText is the most orders that one text gets. The orders after it are counted in one more order.
	STEMaxOrdersPerText = 5
	// steQuotedWords is the count of words that an order quotes from the start of a sentence.
	steQuotedWords = 5
)

// STEReview is the result of the STE check. Orders block. Notes are advice and never block.
type STEReview struct {
	Orders []string
	Notes  []string
}

// Add appends the orders and the notes of other, each with the label in front.
func (r *STEReview) Add(label string, other STEReview) {
	for _, o := range other.Orders {
		r.Orders = append(r.Orders, label+": "+o)
	}
	for _, n := range other.Notes {
		r.Notes = append(r.Notes, label+": "+n)
	}
}

// ReviewSTE checks one text. A limit over 0 is the word limit of every sentence. A limit of 0 gives each
// sentence the limit of its kind (the vault doc). Each text gets at most STEMaxOrdersPerText orders.
func ReviewSTE(text string, limit int) STEReview {
	rep := ste.LintStrict(text, limit)
	paras := ste.ParagraphCounts(text)
	var orders, notes []string
	for _, v := range rep.Violations {
		sen := rep.Sentences[v.Index]
		maxWords := limit
		if maxWords <= 0 {
			maxWords = ste.LimitOf(sen.Kind)
		}
		orders = append(orders, steOrder(v.Reason, sen, maxWords, paras[v.Index]))
	}
	for _, n := range rep.Notes {
		notes = append(notes, fmt.Sprintf("The sentence that starts with %s may be passive: write it in the active voice.", startOf(rep.Sentences[n.Index].Text)))
	}
	return STEReview{Orders: capSTE(orders), Notes: capSTE(notes)}
}

// STEOrders gives the orders of one text. It is the function that grooming-validate and the write guard share.
func STEOrders(text string, limit int) []string { return ReviewSTE(text, limit).Orders }

// ReviewCardSTE checks the description and each criterion of a card. The labels name the source of each order.
func ReviewCardSTE(c Card) STEReview { return ReviewWriteSTE(Card{}, c) }

// ReviewWriteSTE checks only the text that a write changes: the description when it differs from the one before, and
// each criterion whose text is not in the card before. A criterion that moves to another place keeps its text, so it is
// not checked again. A second copy of an old text is new text: it is checked. Text that the write leaves as it was is
// never checked, so an old card is not frozen by the check. grooming-validate and the write guard share this function,
// so both give the same orders.
func ReviewWriteSTE(before, after Card) STEReview {
	var r STEReview
	if after.Description != before.Description {
		r.Add("Description", ReviewSTE(after.Description, CardDescriptionWordLimit))
	}
	left := make(map[string]int, len(before.Criteria)) // the copies of each old text that no criterion has used yet
	for _, cr := range before.Criteria {
		left[cr.Description]++
	}
	for i, cr := range after.Criteria {
		if left[cr.Description] > 0 {
			left[cr.Description]--
			continue
		}
		r.Add(fmt.Sprintf("Criterion %d", i+1), ReviewSTE(cr.Description, CardCriterionWordLimit))
	}
	return r
}

// ReviewDocSTE checks the text of the vault doc at ref. The frontmatter is not text of the doc. Each sentence gets
// the limit of its kind.
func ReviewDocSTE(ref, text string) STEReview {
	var r STEReview
	r.Add("Doc "+ref, ReviewSTE(stripFrontmatter(text), 0))
	return r
}

// steOrder is the template of one reason. The count of words of an order is at most 20.
func steOrder(reason string, sen ste.Sentence, limit, paragraphSentences int) string {
	q := startOf(sen.Text)
	switch reason {
	case ste.ReasonTooLong:
		return fmt.Sprintf("Shorten the sentence that starts with %s. It has %d words and the limit is %d.", q, sen.Words, limit)
	case ste.ReasonPortuguese:
		return fmt.Sprintf("Write the sentence that starts with %s in English.", q)
	case ste.ReasonParagraph:
		return fmt.Sprintf("Split the paragraph that starts with %s. It has %d sentences and the limit is %d.", q, paragraphSentences, ste.ParagraphLimit)
	case ste.ReasonContraction:
		return fmt.Sprintf("Write the contraction in the sentence that starts with %s as full words.", q)
	case ste.ReasonForm:
		return fmt.Sprintf("Replace the short form in the sentence that starts with %s with plain words.", q)
	}
	// A reason with no template is a gap in this file: the order still names the sentence and the reason.
	return fmt.Sprintf("Fix the sentence that starts with %s: it breaks the rule %s.", q, reason)
}

// startOf quotes the first words of a sentence. A sentence of fewer words than the quote is named in full.
func startOf(sentence string) string {
	w := strings.Fields(sentence)
	if len(w) > steQuotedWords {
		w = w[:steQuotedWords]
	}
	// The end mark of the quote is cut, so the order does not read ".". at the end of the quote.
	return `"` + strings.TrimRight(strings.Join(w, " "), ".!?,;:") + `"`
}

// capSTE keeps the first STEMaxOrdersPerText items and counts the others in one more item.
func capSTE(items []string) []string {
	if len(items) <= STEMaxOrdersPerText {
		return items
	}
	out := append([]string(nil), items[:STEMaxOrdersPerText]...)
	return append(out, fmt.Sprintf("The check does not show %d more items for this text: fix these first, then run it again.", len(items)-STEMaxOrdersPerText))
}

// stripFrontmatter removes the YAML frontmatter at the start of a doc.
func stripFrontmatter(text string) string {
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return text
	}
	rest := text[3:]
	i := strings.Index(rest, "\n---")
	if i < 0 {
		return text
	}
	after := rest[i+4:]
	if nl := strings.IndexByte(after, '\n'); nl >= 0 {
		return after[nl+1:]
	}
	return ""
}
