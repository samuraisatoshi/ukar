
// Package vaultops implements the S1 deterministic analysis stage of
// vault_compress: given a vault document's text and the kanban board's
// current view of the card it mirrors, it proposes removal of content the
// board already controls (checkbox mirrors, duplicated criteria, stale
// title/status/description restatements). It never writes to the vault and
// never calls an LLM — the same (docText, card) pair always yields the same
// CompressionProposal. HTTP wiring and async job orchestration are out of
// scope here (CT-COMPRESS-2).
package vaultops

// Reason classifies why a ProposalItem is a candidate for removal.
type Reason string

const (
	// ReasonMirrorCheckbox: a "- [ ]"/"- [x]" line that names a CD-/CT-/EP-
	// card/task ID, or whose text matches one of the card's acceptance
	// criteria (see MatchThreshold).
	ReasonMirrorCheckbox Reason = "mirror-checkbox"
	// ReasonMirrorCriteria: non-checkbox prose that restates one of the
	// card's acceptance criteria (e.g. a criteria list re-typed as bullets).
	ReasonMirrorCriteria Reason = "mirror-criteria"
	// ReasonDuplicateDescription: a section heading or body that restates
	// the card's Title, Status, or Description.
	ReasonDuplicateDescription Reason = "duplicate-description"
	// ReasonNarrativeCondense: a narrative section (Decisão/Risco/Racional —
	// see Analyze's guardrail) that CT-COMPRESS-2's S2 LLM judge decided to
	// condense rather than delete outright. Unlike the S1 reasons above,
	// items with this reason carry a non-empty ProposalItem.Replacement.
	ReasonNarrativeCondense Reason = "narrative-condense"
)

// Evidence is the board-side fact backing a proposed removal, so a human (or
// CT-COMPRESS-2's writer stage) can verify the proposal against the source of
// truth before acting on it.
type Evidence struct {
	// CardID is the kanban card the item was diffed against.
	CardID string
	// MatchedCriterion is the acceptance-criterion description the item
	// matched, empty when the reason is not criterion-based.
	MatchedCriterion string
	// OverlapScore is the token-containment score (0..1) that triggered the
	// match — see textmatch.go's containment for the exact definition. Set
	// to 1 for ReasonNarrativeCondense items (no containment score applies).
	OverlapScore float64
	// Rationale is the S2 LLM judge's stated reason for condensing a
	// narrative section, empty for S1 (non-LLM) reasons.
	Rationale string
}

// ProposalItem is one candidate change: a single checkbox line or a whole
// section, identified by its 1-indexed line range in the original document
// text so a caller can locate and act on it without re-parsing.
type ProposalItem struct {
	// Heading is the enclosing section's heading text ("" for the preamble
	// before the first heading).
	Heading string
	// StartLine is the 1-indexed first line of the item in the source text.
	StartLine int
	// EndLine is the 1-indexed last line of the item (inclusive); equal to
	// StartLine for single-line (checkbox) items.
	EndLine int
	Reason  Reason
	// Text is the original line/section content the item covers, verbatim.
	Text string
	// Replacement, when non-empty, means this item is a REPLACE (the S2
	// judge's condensed text) rather than a pure delete: ApplyProposal
	// substitutes [StartLine,EndLine] with Replacement instead of dropping
	// it. Empty (the S1 default) means delete the range entirely.
	Replacement string
	Evidence    Evidence
}

// CompressionProposal is the S1 engine's output for one vault document: the
// set of items it proposes removing because the board already controls that
// content. An empty Items slice means the engine found nothing to propose —
// not that the document has no board mirror (see CompressionProposal.CardID).
type CompressionProposal struct {
	// DocPath is the vault-relative path of the analyzed document.
	DocPath string
	// CardID is the associated card, resolved via DeriveCardID; empty when
	// no card could be associated, in which case Items is always empty (there
	// is nothing to diff against).
	CardID string
	Items  []ProposalItem
}

