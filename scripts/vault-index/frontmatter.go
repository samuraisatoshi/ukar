package main

import "strings"

// parseFrontmatter extracts scalar "key: value" pairs from a leading YAML
// frontmatter block delimited by lines that are exactly "---". Only top-level
// scalars are read — indented (nested) lines and list items are skipped — and
// surrounding single/double quotes are stripped from values. Returns an empty
// (non-nil) map when no frontmatter block is present.
func parseFrontmatter(content string) map[string]string {
	out := map[string]string{}
	block, _, ok := frontmatterBounds(content)
	if !ok {
		return out
	}
	for _, line := range block {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// Indented lines belong to a nested mapping and list items are not
		// top-level scalars — skip both. line is non-empty here, so line[0]
		// is safe to index.
		if line[0] == ' ' || line[0] == '\t' || strings.HasPrefix(strings.TrimSpace(line), "-") {
			continue
		}
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.Trim(strings.TrimSpace(line[idx+1:]), "\"'")
		if key != "" {
			out[key] = val
		}
	}
	return out
}

// stripFrontmatter returns content with a leading frontmatter block removed, or
// the original content unchanged when no block is present.
func stripFrontmatter(content string) string {
	if _, rest, ok := frontmatterBounds(content); ok {
		return rest
	}
	return content
}

// frontmatterBounds locates a leading frontmatter block delimited by lines that
// are exactly "---" (trailing spaces/tabs tolerated). It returns the inner
// lines, the text after the closing delimiter, and whether a block was found.
// Line endings are normalized to "\n" before scanning.
func frontmatterBounds(content string) (block []string, rest string, ok bool) {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, "", false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return lines[1:i], strings.Join(lines[i+1:], "\n"), true
		}
	}
	return nil, "", false
}
