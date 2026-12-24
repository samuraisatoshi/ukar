package extractor

// cd1005_ignore_pattern_test.go — CD-1005: trailing-slash patterns must correctly
// match directory paths in matchesIgnorePattern.

import "testing"

func TestMatchesIgnorePattern_TrailingSlash(t *testing.T) {
	cases := []struct {
		pattern string
		relPath string
		want    bool
	}{
		{"mcp/", "mcp", true},
		{"mcp/", "mcp/ukar-code", true},
		{"mcp/", "mcp/ukar-code/server.go", true},
		{"scripts/", "scripts", true},
		{"scripts/", "scripts/hooks/guardrails.js", true},
		{"obsidian-vault/", "obsidian-vault", true},
		{"obsidian-vault/", "obsidian-vault/notes/note.md", true},
		{"vendor", "vendor/foo/bar.go", true},
		{"mcp/", "notmcp/file.go", false},
		{"scripts/", "internal/scripts/foo.go", false},
	}
	for _, c := range cases {
		got := matchesIgnorePattern(c.relPath, []string{c.pattern})
		if got != c.want {
			t.Errorf("matchesIgnorePattern(%q, [%q]) = %v, want %v", c.relPath, c.pattern, got, c.want)
		}
	}
}
