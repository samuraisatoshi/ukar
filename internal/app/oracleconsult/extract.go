package oracleconsult

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// maxErrorChunks/maxAltTools/maxAltKB/maxAltTip bound how many entries each
// bucket contributes to the response so a noisy retrieval never produces an
// unbounded briefing.
const (
	maxErrorChunks = 5
	maxAltTools    = 5
	maxAltKB       = 3
	maxAltTip      = 3
	excerptRunes   = 400
)

// toolNameOf returns the tool_name metadata the OracleChunker stamped on the
// chunk at index time (see internal/infra/chunker/oracle_chunker.go), or
// falls back to source_guide for guides indexed before that convention.
// Never invented — read straight from chunk metadata.
func toolNameOf(r domrag.Result) string {
	if v := r.Chunk.Metadata["tool_name"]; v != "" {
		return v
	}
	return r.Chunk.Metadata["source_guide"]
}

// findByType returns the first result matching toolName and chunkType,
// preserving the score-descending order SearchOracle already returned.
func findByType(results []domrag.Result, toolName, chunkType string) (domrag.Result, bool) {
	for _, r := range results {
		if toolNameOf(r) == toolName && r.Chunk.Metadata["chunk_type"] == chunkType {
			return r, true
		}
	}
	return domrag.Result{}, false
}

// findAllByTypes returns every result matching toolName and any of types.
func findAllByTypes(results []domrag.Result, toolName string, types ...string) []domrag.Result {
	var out []domrag.Result
	for _, r := range results {
		if toolNameOf(r) != toolName {
			continue
		}
		ct := r.Chunk.Metadata["chunk_type"]
		for _, t := range types {
			if ct == t {
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// excerpt trims and truncates s to at most n runes, appending an ellipsis
// when truncated, so long chunk bodies don't blow up the response size.
func excerpt(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// buildProximaAcao extracts the recommended tool + example params from the
// top-matched guide's own -example/-parameters sections (CD-ORACLE-CONSULT-
// WIZARD AC2): the -example section is preferred (it is the guide author's
// own worked invocation); -parameters is the fallback when no example
// section was indexed. Both are quoted verbatim — the chunk body is
// free-form markdown prose, not a structured schema, so re-serialising it as
// invented JSON would risk fabricating parameters the guide never stated.
func buildProximaAcao(results []domrag.Result, topTool string) *ProximaAcao {
	if topTool == "" {
		return nil
	}
	acao := &ProximaAcao{Tool: topTool}
	if ex, ok := findByType(results, topTool, "example"); ok {
		acao.ExemploParams = map[string]string{"example": excerpt(ex.Chunk.Text, excerptRunes)}
		return acao
	}
	if p, ok := findByType(results, topTool, "parameters"); ok {
		acao.ExemploParams = map[string]string{"parameters": excerpt(p.Chunk.Text, excerptRunes)}
	}
	return acao
}

// buildRacional cites the single highest-scoring chunk by its doc_id, so the
// rationale is always traceable to one real retrieved source.
func buildRacional(top domrag.Result) string {
	return fmt.Sprintf("%s (doc_id=%s, score=%.2f): %s",
		toolNameOf(top), top.Chunk.DocID, top.Score, excerpt(top.Chunk.Text, 300))
}

// buildErrosComuns collects the top-matched tool's own errors/antipatterns
// sections, verbatim, capped at maxErrorChunks.
func buildErrosComuns(results []domrag.Result, topTool string) []string {
	chunks := findAllByTypes(results, topTool, "errors", "antipatterns")
	out := make([]string, 0, len(chunks))
	for i, r := range chunks {
		if i >= maxErrorChunks {
			break
		}
		out = append(out, excerpt(r.Chunk.Text, excerptRunes))
	}
	return out
}

// buildAlternativas lists other oracle-matched tools (distinct from
// topTool), in the score-descending order SearchOracle returned them, each
// as a short "tool: excerpt" line. These are genuinely retrieved competing
// matches — not a static suggestion list.
func buildAlternativas(results []domrag.Result, topTool string) []string {
	seen := map[string]bool{topTool: true}
	var out []string
	for _, r := range results {
		tool := toolNameOf(r)
		if tool == "" || seen[tool] {
			continue
		}
		seen[tool] = true
		out = append(out, fmt.Sprintf("oracle:%s: %s", tool, excerpt(r.Chunk.Text, 120)))
		if len(out) >= maxAltTools {
			break
		}
	}
	return out
}

// buildFontes lists the doc_id#chunk_type of every oracle chunk actually
// used to build proxima_acao/racional/erros_comuns, so the response is
// traceable back to its real sources.
func buildFontes(results []domrag.Result, topTool string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(r domrag.Result) {
		key := r.Chunk.DocID + "#" + r.Chunk.Metadata["chunk_type"]
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, "oracle:"+key)
	}
	if len(results) > 0 {
		add(results[0])
	}
	if ex, ok := findByType(results, topTool, "example"); ok {
		add(ex)
	}
	if p, ok := findByType(results, topTool, "parameters"); ok {
		add(p)
	}
	for _, r := range findAllByTypes(results, topTool, "errors", "antipatterns") {
		add(r)
	}
	return out
}

// kbTipAlternativas folds workspace KB/tip matches (CD-ORACLE-CONSULT-WIZARD
// AC1b) into the alternativas bucket, each excerpted from the entry's own
// real content — never invented.
func kbTipAlternativas(entries []kb.KBEntry, tips []tip.Tip) []string {
	var out []string
	for i, e := range entries {
		if i >= maxAltKB {
			break
		}
		out = append(out, fmt.Sprintf("kb:%s: %s", e.ID, excerpt(e.Problem, 120)))
	}
	for i, t := range tips {
		if i >= maxAltTip {
			break
		}
		out = append(out, fmt.Sprintf("tip:%s: %s", t.ID, excerpt(t.Content, 120)))
	}
	return out
}

// kbTipFontes lists the kb:/tip: source ids folded in by kbTipAlternativas.
func kbTipFontes(entries []kb.KBEntry, tips []tip.Tip) []string {
	var out []string
	for i, e := range entries {
		if i >= maxAltKB {
			break
		}
		out = append(out, "kb:"+e.ID)
	}
	for i, t := range tips {
		if i >= maxAltTip {
			break
		}
		out = append(out, "tip:"+t.ID)
	}
	return out
}

