package raghttp

import (
	"encoding/json"
	"net/http"
	"strings"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// searchToolsDefaultK bounds how many oracle chunks SearchOracle fetches
// before deduplication -- larger than the requested limit because several
// chunks (overview/parameters/errors/...) can collapse into the same tool.
const searchToolsDefaultK = 30

type searchToolsReq struct {
	Query  string `json:"query"`
	Detail string `json:"detail"` // "name" | "name_description" (default)
	Limit  int    `json:"limit"`
}

type toolEntry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// handleSearchTools implements oracle.search-tools (EP-071 W1, CD-CODEEXEC-
// SEARCH-TOOLS): the "search_tools" primitive from Anthropic's "Code
// execution with MCP" pattern -- progressive tool discovery starting from
// the cheapest level (names only) instead of loading full tool definitions
// upfront. Reuses SearchOracle verbatim (no new retrieval logic); the only
// new work here is reshaping chunk-level hits into a deduplicated,
// per-TOOL list.
func (h *RagOracleHandlers) handleSearchTools(w http.ResponseWriter, r *http.Request) {
	var req searchToolsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	detail := req.Detail
	if detail == "" {
		detail = "name_description"
	}
	if detail != "name" && detail != "name_description" {
		httputil.WriteError(w, http.StatusBadRequest, "detail must be \"name\" or \"name_description\"")
		return
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}

	results, err := h.svc.SearchOracle(r.Context(), req.Query, searchToolsDefaultK)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}

	tools := dedupeTools(results, detail, limit)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

// dedupeTools reshapes score-ranked oracle chunks into a deduplicated,
// per-tool list (score-descending order preserved, first occurrence wins),
// capped at limit. The canonical tool name prefers the chunk's own
// related_tools frontmatter (the real, callable identifier) over tool_name
// (a documentation-slug derived from the H2 heading, which can diverge from
// the real name -- e.g. a guide titled "errors-cardtask" documents
// cardtask_move, not a tool literally named "errors-cardtask").
func dedupeTools(results []domrag.Result, detail string, limit int) []toolEntry {
	seen := make(map[string]bool)
	var out []toolEntry
	for _, r := range results {
		for _, name := range canonicalToolNames(r.Chunk.Metadata) {
			if seen[name] {
				continue
			}
			seen[name] = true
			entry := toolEntry{Name: name}
			if detail == "name_description" {
				entry.Description = firstSentence(r.Chunk.Text)
			}
			out = append(out, entry)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// canonicalToolNames returns the real, callable tool identifiers for a
// chunk: every entry of related_tools when present (a guide section can
// legitimately document more than one tool), otherwise a single-element
// slice with tool_name as a fallback (older/thinner guides without
// related_tools populated yet).
func canonicalToolNames(meta map[string]string) []string {
	if raw := meta["related_tools"]; raw != "" {
		var names []string
		if err := json.Unmarshal([]byte(raw), &names); err == nil && len(names) > 0 {
			return names
		}
	}
	if tn := meta["tool_name"]; tn != "" {
		return []string{tn}
	}
	return nil
}

// firstSentence returns the first sentence of a chunk's body text, skipping
// the search_phrases preamble and the "## heading" line that oracle chunks
// carry ahead of their actual prose (CD-CODEEXEC-SEARCH-TOOLS). Falls back
// to the whole trimmed text when no heading marker is found.
func firstSentence(text string) string {
	body := text
	if idx := strings.Index(text, "\n\n"); idx >= 0 {
		lines := strings.SplitN(text, "\n", -1)
		for i, ln := range lines {
			if strings.HasPrefix(ln, "## ") {
				body = strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
				break
			}
		}
	}
	body = strings.TrimSpace(body)
	for _, sep := range []string{". ", "? ", "! "} {
		if idx := strings.Index(body, sep); idx > 0 {
			return body[:idx+1]
		}
	}
	return body
}
