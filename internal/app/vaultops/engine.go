
package vaultops

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// narrativeHeadingKeywords mark sections that carry free-form decision/risk/
// rationale narrative (PT+EN). Per vault-ssot-policy, narrative is never a
// board mirror and must never be proposed for removal: a section whose
// heading contains any of these (case-insensitive substring match) is
// skipped entirely by Analyze — checkboxes and all — regardless of how
// closely its content would otherwise match the card.
var narrativeHeadingKeywords = []string{
	"decis",   // decisão, decisões, decision(s)
	"risco", "risk",
	"racional", "rationale",
	"motiva", // motivação, motivation
	"trade-off", "trade off", "tradeoff",
	"alternativ", // alternativa(s), alternative(s)
	"context", "contexto",
	"discuss", // discussão, discussion
	"reflex",  // reflexão
	"narrativ",
}

// Engine is the deterministic S1 analysis stage of vault_compress. See the
// package doc for the full contract.
type Engine struct {
	cards CardReader
}

// NewEngine constructs an Engine backed by cards for card lookups.
func NewEngine(cards CardReader) *Engine {
	return &Engine{cards: cards}
}

// Analyze proposes removals for docText, a document located at docPath. The
// associated card is resolved via DeriveCardID; a document with no
// resolvable card ID yields an empty proposal (nothing to diff against) and
// a nil error — that is the expected shape for vault documents that simply
// aren't card mirrors, not a failure.
func (e *Engine) Analyze(ctx context.Context, docPath, docText string) (CompressionProposal, error) {
	proposal := CompressionProposal{DocPath: docPath}

	cardID := DeriveCardID(docPath, docText)
	if cardID == "" {
		return proposal, nil
	}
	proposal.CardID = cardID

	card, err := e.cards.GetCard(ctx, cardID)
	if err != nil {
		return CompressionProposal{}, fmt.Errorf("vaultops: analyze %s: get card %s: %w", docPath, cardID, err)
	}

	for _, sec := range parseSections(strings.Split(docText, "\n")) {
		if isNarrativeHeading(sec.Heading) {
			continue
		}
		proposal.Items = append(proposal.Items, checkboxItems(sec, card)...)
		if item, ok := duplicateDescriptionItem(sec, card); ok {
			proposal.Items = append(proposal.Items, item)
		}
	}
	return proposal, nil
}

func isNarrativeHeading(heading string) bool {
	h := normalize(heading)
	for _, kw := range narrativeHeadingKeywords {
		if strings.Contains(h, kw) {
			return true
		}
	}
	return false
}

// checkboxItems returns one ProposalItem per checkbox line in sec that
// mirrors board data: either the line names a CD-/CT-/EP- ID directly, or
// its text matches (containment >= MatchThreshold) one of the card's
// acceptance criteria. A checkbox line matching neither is a genuine
// checklist item and is never proposed — this is the sole gate for AC1.
func checkboxItems(sec section, card kanban.Card) []ProposalItem {
	var items []ProposalItem
	for i, line := range sec.Lines {
		text, _, ok := checkboxText(line)
		if !ok {
			continue
		}
		lineNo := sec.StartLine + 1 + i

		if cardIDTokenRE.MatchString(text) {
			items = append(items, ProposalItem{
				Heading: sec.Heading, StartLine: lineNo, EndLine: lineNo,
				Reason: ReasonMirrorCheckbox, Text: line,
				Evidence: Evidence{CardID: card.ID, OverlapScore: 1},
			})
			continue
		}
		if desc, score, ok := bestCriterionMatch(text, card.Criteria); ok {
			items = append(items, ProposalItem{
				Heading: sec.Heading, StartLine: lineNo, EndLine: lineNo,
				Reason: ReasonMirrorCheckbox, Text: line,
				Evidence: Evidence{CardID: card.ID, MatchedCriterion: desc, OverlapScore: score},
			})
		}
	}
	return items
}

// bestCriterionMatch returns the description and score of the
// highest-scoring criterion whose text containment-matches text at or above
// MatchThreshold, or ok=false if none clears the bar.
func bestCriterionMatch(text string, criteria []kanban.Criterion) (desc string, score float64, ok bool) {
	best := 0.0
	for _, c := range criteria {
		if s := containment(text, c.Description); s > best {
			best = s
			desc = c.Description
		}
	}
	if best >= MatchThreshold {
		return desc, best, true
	}
	return "", 0, false
}

// duplicateDescriptionItem flags a non-checkbox section whose heading or body
// substantially restates the card's Title, Status, or Description — a stale
// or redundant mirror of board metadata rather than original narrative.
// Priority when several would match: Description (whole-section prose
// duplication) is the strongest signal, then Title (heading restatement),
// then a literal "Status: <value>" line; at most one item is returned per
// section since in practice a scope-doc section duplicates board data in one
// of these ways, not several at once.
func duplicateDescriptionItem(sec section, card kanban.Card) (ProposalItem, bool) {
	body := strings.Join(sec.Lines, "\n")

	if card.Description != "" {
		full := sec.Heading + "\n" + body
		if score := containment(full, card.Description); score >= MatchThreshold {
			return ProposalItem{
				Heading: sec.Heading, StartLine: sec.StartLine, EndLine: sec.EndLine,
				Reason: ReasonDuplicateDescription, Text: body,
				Evidence: Evidence{CardID: card.ID, OverlapScore: score},
			}, true
		}
	}
	if card.Title != "" && sec.Heading != "" {
		if score := containment(sec.Heading, card.Title); score >= MatchThreshold {
			return ProposalItem{
				Heading: sec.Heading, StartLine: sec.StartLine, EndLine: sec.StartLine,
				Reason: ReasonDuplicateDescription, Text: sec.Heading,
				Evidence: Evidence{CardID: card.ID, OverlapScore: score},
			}, true
		}
	}
	if lineNo, value, ok := statusLine(sec.Lines, sec.StartLine); ok && strings.EqualFold(value, string(card.Status)) {
		return ProposalItem{
			Heading: sec.Heading, StartLine: lineNo, EndLine: lineNo,
			Reason: ReasonDuplicateDescription, Text: fmt.Sprintf("status: %s", value),
			Evidence: Evidence{CardID: card.ID, OverlapScore: 1},
		}, true
	}
	return ProposalItem{}, false
}

