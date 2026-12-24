package oracleaudit

import (
	"regexp"
	"strings"
)

// mcpPrefixRE strips a leading MCP bundle prefix such as "mcp__ukar-code__"
// (the form Claude-family clients present tool names in), leaving the bare
// dotted/underscored tool name for comparison.
var mcpPrefixRE = regexp.MustCompile(`^mcp__[a-z0-9-]+__`)

// NormalizeToolName canonicalizes a tool name for alias-insensitive
// comparison: lower-cases it, strips any "mcp__<server>__" prefix, and
// unifies the namespace separator so "rag.vault-search" and
// "rag_vault-search" compare equal. Hyphens inside a segment (e.g.
// "vault-search") are left untouched — only the dot/underscore separator
// is ambiguous in the wild (stale guides and some MCP clients rewrite "."
// to "_" because tool names must match a client-side identifier pattern).
func NormalizeToolName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	n = mcpPrefixRE.ReplaceAllString(n, "")
	n = strings.ReplaceAll(n, "_", ".")
	return n
}

// firstHyphenToDot promotes the first hyphen in a normalized (dot-free) name
// to a dot, mirroring how oracle guide H2 headings sometimes spell a
// "domain.action-word" tool name as "domain-action-word" (heading slugs are
// plain text; some guides write the domain/action separator as a hyphen
// instead of a literal dot — e.g. "icg-derive-consumers" for the real tool
// "icg.derive-consumers"). Returns ok=false when name already has a dot (no
// promotion needed) or has no hyphen to promote.
func firstHyphenToDot(name string) (promoted string, ok bool) {
	if strings.Contains(name, ".") {
		return "", false
	}
	idx := strings.Index(name, "-")
	if idx < 0 {
		return "", false
	}
	return name[:idx] + "." + name[idx+1:], true
}
