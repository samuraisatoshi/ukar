package vaultdedup

import (
	"regexp"
	"strings"
)

var collapseWhitespace = regexp.MustCompile(`\s+`)

// normalizeSection lowercases, trims, and collapses internal whitespace runs
// to a single space, so containment comparison ignores formatting noise
// (indentation, trailing spaces, line-break style) between two otherwise
// identical sections.
func normalizeSection(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return collapseWhitespace.ReplaceAllString(s, " ")
}

// tokenSet splits a normalized section into a set of unique whitespace-
// delimited tokens.
func tokenSet(normalized string) map[string]struct{} {
	toks := strings.Fields(normalized)
	set := make(map[string]struct{}, len(toks))
	for _, t := range toks {
		set[t] = struct{}{}
	}
	return set
}

// containment returns |tokens(a) ∩ tokens(b)| / min(|tokens(a)|, |tokens(b)|)
// — the fraction of the SMALLER section's tokens also present in the other.
// Containment (not Jaccard) is used because a duplicate is often a strict
// subset/superset of the other (one doc quotes or extends the other's
// section), which a symmetric Jaccard score would under-report. Returns 0
// when either section normalizes to no tokens.
func containment(a, b string) float64 {
	setA := tokenSet(normalizeSection(a))
	setB := tokenSet(normalizeSection(b))
	if len(setA) == 0 || len(setB) == 0 {
		return 0
	}
	small, big := setA, setB
	if len(big) < len(small) {
		small, big = big, small
	}
	hits := 0
	for t := range small {
		if _, ok := big[t]; ok {
			hits++
		}
	}
	return float64(hits) / float64(len(small))
}

// maxExcerptRunes bounds SeedExcerpt/CandidateExcerpt (DedupProposal) so the
// LLM-judgment prompt (CT-DEDUP-2) stays cheap regardless of source chunk size.
const maxExcerptRunes = 600

// truncateExcerpt trims s and caps it to maxExcerptRunes, appending an
// ellipsis when truncated. Rune-safe (never splits a multi-byte character).
func truncateExcerpt(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxExcerptRunes {
		return string(r)
	}
	return string(r[:maxExcerptRunes]) + "…"
}

// minSubstantiveContentTokens is the floor (in whitespace-delimited tokens,
// AFTER stripping a single leading markdown heading line, if present) a
// section's text must clear to count as duplicate-detection evidence at
// all. Below this floor a section is "trivial" — e.g. an empty "## Scope"
// heading with no body, a boilerplate pattern repeated verbatim across
// thousands of scope docs in this vault. A trivial section's containment
// must never confirm a mechanical drop/merge on its own (CT-DEDUPFIX-3: a
// heading-only match falsely confirmed a drop between two completely
// unrelated cards — "2/2 seções >= 0.85", both sections just "## Scope").
const minSubstantiveContentTokens = 15

// headingLineRE matches a markdown ATX heading line ("#" through "######"
// followed by whitespace).
var headingLineRE = regexp.MustCompile(`^#{1,6}\s+`)

// stripLeadingHeading removes a single leading markdown heading line (e.g.
// "## Scope") from text, if present, returning only the body that follows.
// Text with no leading heading line is returned unchanged — there is
// nothing to strip, the whole text is content.
func stripLeadingHeading(text string) string {
	trimmed := strings.TrimLeft(text, "\n\r\t ")
	firstLine, rest := trimmed, ""
	if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
		firstLine, rest = trimmed[:idx], trimmed[idx+1:]
	}
	if headingLineRE.MatchString(firstLine) {
		return rest
	}
	return text
}

// isTrivialSection reports whether text has fewer than
// minSubstantiveContentTokens tokens of content beyond a single leading
// markdown heading line.
func isTrivialSection(text string) bool {
	body := stripLeadingHeading(text)
	return len(strings.Fields(normalizeSection(body))) < minSubstantiveContentTokens
}
