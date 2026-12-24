package oracleconsult

import (
	"fmt"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// buildAdvisorCoveredResponse builds the covered ConsultResponse for
// CT-CONSULT-2 AC2: oracle-search missed but the tool-advisor's own top
// match cleared the same threshold. top.Name becomes proxima_acao.tool;
// exemplo_params is intentionally left empty — a ToolMatch carries no
// structured parameters (unlike an oracle guide's -example/-parameters
// chunk), so nothing is fabricated here.
func buildAdvisorCoveredResponse(top ToolMatch, matches []ToolMatch) ConsultResponse {
	exclude := map[string]bool{top.Name: true}
	return ConsultResponse{
		Covered:      true,
		ProximaAcao:  &ProximaAcao{Tool: top.Name},
		Racional:     fmt.Sprintf("tool-advisor:%s (score=%.2f): %s", top.Name, top.Score, excerpt(top.Description, 300)),
		Alternativas: advisorAlternativas(matches, exclude),
		Fontes:       append([]string{"tool-advisor:" + top.Name}, advisorFontes(matches, exclude)...),
	}
}

// toolsInResults returns the set of distinct tool names already present in
// an oracle-search result set (topTool plus every alternate tool
// oracle-search itself surfaced). Used to dedup tool-advisor enrichment
// against what the oracle path already listed (CT-CONSULT-2 AC3).
func toolsInResults(results []domrag.Result, topTool string) map[string]bool {
	seen := map[string]bool{topTool: true}
	for _, r := range results {
		if t := toolNameOf(r); t != "" {
			seen[t] = true
		}
	}
	return seen
}

// advisorAlternativas maps tool-advisor matches not already in exclude into
// "tool-advisor:<name>: <excerpt>" alternativas lines, capped at
// maxAltTools. exclude is never mutated (a private copy is used), so the
// same set can be reused by advisorFontes for the identical filter/cap.
func advisorAlternativas(matches []ToolMatch, exclude map[string]bool) []string {
	seen := copyToolSet(exclude)
	var out []string
	for _, m := range matches {
		if m.Name == "" || seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, fmt.Sprintf("tool-advisor:%s: %s", m.Name, excerpt(m.Description, 120)))
		if len(out) >= maxAltTools {
			break
		}
	}
	return out
}

// advisorFontes lists the tool-advisor:<name> source ids folded in by
// advisorAlternativas (same filter/cap), so fontes stays traceable to the
// exact matches used.
func advisorFontes(matches []ToolMatch, exclude map[string]bool) []string {
	seen := copyToolSet(exclude)
	var out []string
	for _, m := range matches {
		if m.Name == "" || seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, "tool-advisor:"+m.Name)
		if len(out) >= maxAltTools {
			break
		}
	}
	return out
}

// copyToolSet returns a shallow copy of a tool-name set so callers can pass
// their exclusion set to multiple builders without cross-mutation.
func copyToolSet(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

