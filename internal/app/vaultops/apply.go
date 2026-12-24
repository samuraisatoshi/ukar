
package vaultops

import "strings"

// ApplyProposal returns docText with every item in items applied: a delete
// (Replacement == "") drops [StartLine,EndLine] entirely; a replace
// (Replacement != "", the S2 condensed text) substitutes that range with
// Replacement instead. Pure and deterministic — no I/O, no LLM. Items are
// applied by line range regardless of order in items; out-of-bounds items
// (StartLine/EndLine outside [1,len(lines)], or StartLine > EndLine) are
// skipped defensively rather than corrupting the document.
func ApplyProposal(docText string, items []ProposalItem) string {
	lines := strings.Split(docText, "\n")
	n := len(lines)

	// drop[i] marks a line for removal; replace holds a substitute for the
	// FIRST line of a replace-range (its remaining lines are dropped too) so
	// a multi-line section collapses to Replacement's own line count.
	drop := make([]bool, n+1) // 1-indexed; index 0 unused
	replace := make(map[int]string, len(items))

	for _, it := range items {
		if it.StartLine < 1 || it.EndLine < it.StartLine || it.EndLine > n {
			continue
		}
		for l := it.StartLine; l <= it.EndLine; l++ {
			drop[l] = true
		}
		if it.Replacement != "" {
			replace[it.StartLine] = it.Replacement
		}
	}

	out := make([]string, 0, n)
	for i, line := range lines {
		lineNo := i + 1
		if r, ok := replace[lineNo]; ok {
			out = append(out, r)
			continue
		}
		if drop[lineNo] {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

