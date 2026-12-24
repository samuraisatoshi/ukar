
package vaultops

import (
	"regexp"
	"strings"
)

// MatchThreshold is the minimum token-containment score (0..1) for a line or
// section to be treated as mirroring board data. Chosen empirically: high
// enough that unrelated prose sharing a few common words never matches, low
// enough to tolerate the light rewording (bullet markers, bold, punctuation,
// word order) that separates a vault mirror from the board's stored text.
const MatchThreshold = 0.8

var tokenSplitRE = regexp.MustCompile(`[^a-z0-9]+`)

// normalize lowercases, trims, and collapses internal whitespace — the shared
// baseline every comparison in this package builds on.
func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// tokenSet splits a normalized string into the set of its non-empty
// alphanumeric tokens.
func tokenSet(s string) map[string]struct{} {
	parts := tokenSplitRE.Split(normalize(s), -1)
	set := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		if p != "" {
			set[p] = struct{}{}
		}
	}
	return set
}

// containment reports what fraction of ref's tokens also appear in text —
// i.e. how much of ref is "found inside" text. Order-insensitive and
// asymmetric by design: text is expected to be the (possibly longer, possibly
// reworded) vault content, ref the shorter board-side value being searched
// for, so extra tokens in text (list markers, surrounding prose) never
// penalize the score. An empty ref never matches (nothing to mirror).
func containment(text, ref string) float64 {
	refTokens := tokenSet(ref)
	if len(refTokens) == 0 {
		return 0
	}
	textTokens := tokenSet(text)
	hit := 0
	for t := range refTokens {
		if _, ok := textTokens[t]; ok {
			hit++
		}
	}
	return float64(hit) / float64(len(refTokens))
}

