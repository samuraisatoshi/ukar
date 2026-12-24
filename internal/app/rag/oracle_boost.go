// oracle_boost.go — lexical boost for oracle search ranking (CD-1167).
//
// Pure-semantic ranking (embeddinggemma cosine) leaves tool-name and strong-keyword
// queries at the noise floor: the owning guide does not surface even when the query
// names its tool. This layer adds an additive, capped boost when the query names a
// tool (tool_name/related_tools) or overlaps a guide's title/tags/search_phrases, so
// the semantic score stays the base but lexical relevance can promote the right guide.
package ragapp

import (
	"regexp"
	"strings"
)

var oracleTokenSep = regexp.MustCompile(`[^a-z0-9]+`)

// Boost weights. Tool matches dominate (the query naming a tool is a strong signal);
// phrase overlap is a weak tiebreaker. All boosts are additive on top of the cosine
// score and individually capped so they can promote but not fully override semantics.
const (
	oracleToolWeight  = 0.40 // per fully-matched tool (all tool tokens in query), capped by oracleToolCap
	oracleToolCap     = 0.50
	oraclePhraseHit   = 0.03 // per query token found in title/tags/search_phrases
	oraclePhraseCap   = 0.15
	oracleMinTokenLen = 3
)

// normalizeOracleTokens lowercases and splits on non-alphanumeric runs, dropping
// tokens shorter than oracleMinTokenLen. Separator-insensitive by construction:
// "agent_broadcast", "agent.broadcast" and "agent-broadcast" all yield [agent broadcast].
func normalizeOracleTokens(s string) []string {
	parts := oracleTokenSep.Split(strings.ToLower(s), -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) >= oracleMinTokenLen {
			out = append(out, p)
		}
	}
	return out
}

// tokenSet builds a presence set from a normalized token slice.
func tokenSet(tokens []string) map[string]bool {
	m := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		m[t] = true
	}
	return m
}

// splitToolList extracts individual tool identifiers from a related_tools value
// (JSON array string like ["agent_send","agent_broadcast"]) or a plain tool_name.
func splitToolList(s string) []string {
	s = strings.NewReplacer("[", " ", "]", " ", `"`, " ", ",", " ").Replace(s)
	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// oracleKeywordBoost returns the additive lexical boost for one chunk's metadata,
// given the query's normalized token set. A tool contributes oracleToolWeight only
// on a FULL match — every token of the tool name is present in the query — so a
// generic shared token (e.g. "workspace") never partially matches many workspace_*
// tools and saturates the cap. Tool matching is separator-insensitive. Phrase
// overlap against title/tags/search_phrases adds a small capped bonus.
func oracleKeywordBoost(queryTokens map[string]bool, meta map[string]string) float32 {
	var tool float32
	// Only real tool identifiers (related_tools) — NOT tool_name, which is the guide
	// slug (e.g. "workspace-kb" → ["workspace"] after the 2-char "kb" is dropped) and
	// would false-match a generic query token. Require >=2 tokens so a tool that
	// reduces to a single common word never fires on a generic query.
	for _, t := range splitToolList(meta["related_tools"]) {
		toks := normalizeOracleTokens(t)
		if len(toks) < 2 {
			continue
		}
		full := true
		for _, tk := range toks {
			if !queryTokens[tk] {
				full = false
				break
			}
		}
		if full {
			tool += oracleToolWeight
		}
	}
	if tool > oracleToolCap {
		tool = oracleToolCap
	}

	var phrase float32
	for _, tk := range normalizeOracleTokens(meta["title"] + " " + meta["tags"] + " " + meta["search_phrases"]) {
		if queryTokens[tk] {
			phrase += oraclePhraseHit
		}
	}
	if phrase > oraclePhraseCap {
		phrase = oraclePhraseCap
	}
	return tool + phrase
}
