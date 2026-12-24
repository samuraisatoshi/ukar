
package kbhttp

import "strings"

// designDecisionKeywords triggers a KB capture hint when found in card title/description (CD-963).
var designDecisionKeywords = []string{
	"decided", "decidiu", "decidimos", "escolhemos", "trade-off",
	"por que não", "why not", "approach:", "decisão:", "architecture",
	"design decision", "we chose", "optamos",
}

// designDecisionHint returns a non-empty suggestion when text looks like a design decision.
func designDecisionHint(title, description string) string {
	lower := strings.ToLower(title + " " + description)
	for _, kw := range designDecisionKeywords {
		if strings.Contains(lower, kw) {
			return "Parece uma decisão de design — capture via workspace_kb-add para ficar visível em sessões futuras."
		}
	}
	return ""
}

