package raghttp

// workspace_ignore_test.go — CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING
// regression tests: readIgnorePatterns must UNION the canonical baseline
// with any custom .domain-and-rag-ignore patterns, never replace it. Before
// this fix, a workspace whose ignore file existed but forgot an entry (e.g.
// "node_modules") lost baseline protection entirely.

import (
	"os"
	"path/filepath"
	"testing"
)

func hasPattern(patterns []string, want string) bool {
	for _, p := range patterns {
		if p == want {
			return true
		}
	}
	return false
}

// TestReadIgnorePatterns_NoFile_ReturnsBaseline verifies the canonical
// baseline is returned when the workspace has no .domain-and-rag-ignore.
func TestReadIgnorePatterns_NoFile_ReturnsBaseline(t *testing.T) {
	root := t.TempDir()
	patterns := readIgnorePatterns(root)
	if !hasPattern(patterns, "node_modules") || !hasPattern(patterns, "dist") {
		t.Fatalf("expected baseline defaults when no ignore file exists, got %v", patterns)
	}
}

// TestReadIgnorePatterns_EmptyFile_ReturnsBaseline verifies an ignore file
// with only comments/blank lines still yields the full baseline.
func TestReadIgnorePatterns_EmptyFile_ReturnsBaseline(t *testing.T) {
	root := t.TempDir()
	writeIgnoreFile(t, root, "# nothing here\n\n")
	patterns := readIgnorePatterns(root)
	if !hasPattern(patterns, "node_modules") || !hasPattern(patterns, "vendor") {
		t.Fatalf("expected baseline defaults for an effectively-empty ignore file, got %v", patterns)
	}
}

// TestReadIgnorePatterns_PartialFile_StillProtectsForgottenEntries is the
// core regression: a workspace's ignore file lists only "coverage" (forgets
// node_modules, dist, etc.) — the walker must still be protected against
// every baseline entry, not just what the file happens to mention.
func TestReadIgnorePatterns_PartialFile_StillProtectsForgottenEntries(t *testing.T) {
	root := t.TempDir()
	writeIgnoreFile(t, root, "coverage\n")
	patterns := readIgnorePatterns(root)

	for _, want := range []string{"node_modules", "dist", "vendor", "build"} {
		if !hasPattern(patterns, want) {
			t.Errorf("baseline entry %q must survive even though the ignore file forgot it; got %v", want, patterns)
		}
	}
	if !hasPattern(patterns, "coverage") {
		t.Errorf("custom entry %q from the ignore file must be present; got %v", "coverage", patterns)
	}
}

// TestReadIgnorePatterns_CustomEntryNotDuplicated verifies a custom pattern
// that happens to already be in the baseline isn't duplicated.
func TestReadIgnorePatterns_CustomEntryNotDuplicated(t *testing.T) {
	root := t.TempDir()
	writeIgnoreFile(t, root, "node_modules\nmy-custom-dir\n")
	patterns := readIgnorePatterns(root)

	count := 0
	for _, p := range patterns {
		if p == "node_modules" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected \"node_modules\" exactly once, got %d occurrences in %v", count, patterns)
	}
	if !hasPattern(patterns, "my-custom-dir") {
		t.Errorf("expected custom entry \"my-custom-dir\" to be present, got %v", patterns)
	}
}

func writeIgnoreFile(t *testing.T, root, content string) {
	t.Helper()
	path := filepath.Join(root, ragIgnoreFilename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write ignore file: %v", err)
	}
}
