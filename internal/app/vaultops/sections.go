
package vaultops

import (
	"regexp"
	"strings"
)

// section is a flat, heading-delimited block of a markdown document: the
// heading line itself plus every line up to (not including) the next heading
// of any level or EOF. Sections are deliberately NOT nested — the same
// convention already used by the vault infra's own heading scan
// (internal/infra/vault/fs_repository.go's parseSections/scopeToSection,
// matched by heading text via strings.EqualFold): a level-3 subsection is a
// sibling, not a child, of its enclosing level-2 section for line-range
// purposes. That parser is unexported infra-layer code, so it is not reused
// directly (an app-layer package must not import infra); this is a small,
// self-contained re-implementation of the same heading-split rule.
type section struct {
	Heading   string
	Level     int
	StartLine int // 1-indexed, the heading line itself (0 for the preamble)
	EndLine   int // 1-indexed, inclusive, last content line before next heading/EOF
	// Lines holds content lines only — the heading line is excluded, and
	// Lines[i] is at document line StartLine+1+i.
	Lines []string
}

var headingRE = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*$`)

// parseSections splits a document's lines into flat, non-overlapping
// sections. Content preceding the first heading (if any) is returned as a
// section with an empty Heading and Level 0; a document with no heading at
// all yields exactly one such section covering every line.
func parseSections(lines []string) []section {
	var out []section
	cur := section{StartLine: 0}

	flush := func(endLine int) {
		cur.EndLine = endLine
		// Keep any heading section (even one with zero content lines — a
		// heading immediately followed by another heading is still valid)
		// and keep the headless preamble only when it actually has content.
		if cur.Heading != "" || len(cur.Lines) > 0 {
			out = append(out, cur)
		}
	}

	for i, line := range lines {
		lineNo := i + 1
		if m := headingRE.FindStringSubmatch(line); m != nil {
			flush(lineNo - 1)
			cur = section{Heading: m[2], Level: len(m[1]), StartLine: lineNo}
			continue
		}
		cur.Lines = append(cur.Lines, line)
	}
	flush(len(lines))
	return out
}

var checkboxRE = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]\s+(.*)$`)

// checkboxText reports whether line is a markdown checkbox item ("- [ ] "/
// "- [x] ") and, if so, its trimmed text and checked state.
func checkboxText(line string) (text string, checked, ok bool) {
	m := checkboxRE.FindStringSubmatch(line)
	if m == nil {
		return "", false, false
	}
	return strings.TrimSpace(m[2]), m[1] != " ", true
}

// cardIDTokenRE matches a card/task/epic ID as an all-caps, hyphen-joined
// token (e.g. "CD-999", "CT-COMPRESS-1", "CD-VAULT-CHUNKER-DOCCLASS"). Each
// hyphen must be followed by at least one uppercase letter or digit, so a
// lowercase filename suffix (e.g. the "-scope" in "CD-123-scope.md") is never
// swallowed into the match.
var cardIDTokenRE = regexp.MustCompile(`\b(?:CD|CT|EP)(?:-[A-Z0-9]+)+\b`)

// DeriveCardID resolves the kanban card a vault document mirrors: the
// document's frontmatter `card:` key takes priority (same convention as
// VaultChunker, internal/infra/chunker/vault_chunker.go), falling back to the
// first CD-/CT-/EP- token found in the file's base name (e.g.
// "CD-123-scope.md"). Returns "" when neither source yields an ID.
func DeriveCardID(docPath, docText string) string {
	if id := frontmatterCardID(docText); id != "" {
		return id
	}
	base := docPath
	if idx := strings.LastIndexAny(base, "/\\"); idx >= 0 {
		base = base[idx+1:]
	}
	return cardIDTokenRE.FindString(base)
}

// frontmatterCardID parses a leading "---"-delimited YAML block for a
// top-level "card" scalar key (no lists, no nested maps — matches the vault's
// scope-doc frontmatter convention). Text without a leading "---" line
// yields "".
func frontmatterCardID(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" {
			break
		}
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		if key != "card" {
			continue
		}
		return strings.Trim(strings.TrimSpace(trimmed[idx+1:]), `"'`)
	}
	return ""
}

var statusLineRE = regexp.MustCompile(`(?i)^\s*(?:\*\*)?status(?:\*\*)?\s*:\s*(.+?)\s*$`)

// statusLine finds the first literal "Status: <value>" line within a
// section's content lines, returning its absolute 1-indexed document line
// number and the trimmed captured value. sectionStart is the section's
// heading line number (0 for the headless preamble).
func statusLine(lines []string, sectionStart int) (lineNo int, value string, ok bool) {
	for i, line := range lines {
		m := statusLineRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		return sectionStart + 1 + i, strings.Trim(m[1], "`*_\"'"), true
	}
	return 0, "", false
}
