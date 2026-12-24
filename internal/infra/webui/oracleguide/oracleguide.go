// Package oracleguide renders a single H2 section of a docs/oracle-guides/
// <slug>.md file to HTML, for embedding in webui pages that want to show live
// Oracle guide content instead of a hand-copied duplicate (CD-ORACLE-GUIDE-RENDERER).
//
// Deliberately independent from internal/infra/chunker.OracleChunker: that
// parser also derives RAG metadata (chunk_type, search_phrases) this reader
// has no use for, and grooming review flagged sharing one parser across the
// RAG-indexing and HTML-rendering consumers as a coupling risk neither needs.
// Duplicating ~15 lines of section-splitting is cheaper than that coupling.
package oracleguide

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// markdown is configured with GFM (tables, strikethrough, autolinks) because
// Oracle guides use GitHub-flavored markdown tables in several sections
// (CD-ORACLE-GUIDE-RENDERER audit: 125/240 guides use tables or bullets).
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// Reader renders Oracle guide sections straight from disk, so a guide edit is
// reflected immediately -- no rebuild of ukar-core required.
type Reader struct {
	guidesDir string
}

// NewReader resolves guidesDir through, in order: $UKAR_ORACLE_GUIDES_PATH,
// $REPO_ROOT/docs/oracle-guides (same as oracle.ReindexService -- kept as a
// local copy rather than an import of internal/app/oracle to avoid an
// infra->app dependency), the directory next to the running binary
// (../docs/oracle-guides -- matches scripts/package.sh, which places the
// binary at <pkg>/bin/ukar-core and the guides at <pkg>/docs/oracle-guides;
// this is what makes a packaged/service-launched binary find them when cwd
// isn't the install dir and REPO_ROOT isn't set), and finally cwd/docs/
// oracle-guides (dev fallback: ./dev/run.sh cds into the repo root first).
// Each candidate after the two explicit overrides is accepted only if it
// exists on disk, so a packaged install doesn't silently fall through to an
// unrelated cwd that happens to also have a docs/ directory.
func NewReader() *Reader {
	if dir := os.Getenv("UKAR_ORACLE_GUIDES_PATH"); dir != "" {
		return &Reader{guidesDir: dir}
	}
	if root := os.Getenv("REPO_ROOT"); root != "" {
		return &Reader{guidesDir: filepath.Join(root, "docs", "oracle-guides")}
	}
	if exe, err := os.Executable(); err == nil {
		if candidate := executableRelativeGuidesDir(exe); candidate != "" {
			return &Reader{guidesDir: candidate}
		}
	}
	wd, _ := os.Getwd()
	return &Reader{guidesDir: filepath.Join(wd, "docs", "oracle-guides")}
}

// executableRelativeGuidesDir returns ../docs/oracle-guides next to exePath
// if that directory actually exists, "" otherwise. A pure function of its
// input so the packaged-layout resolution is testable without depending on
// the real os.Executable() (which, under `go test`, is the test binary, not
// ukar-core).
func executableRelativeGuidesDir(exePath string) string {
	candidate := filepath.Join(filepath.Dir(exePath), "..", "docs", "oracle-guides")
	if dirExists(candidate) {
		return candidate
	}
	return ""
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// RenderSection returns the body of "## sectionSlug" in guideSlug.md rendered
// to HTML via goldmark. Returns an error naming the missing guide or section --
// never empty HTML -- so a broken reference in a template fails loud.
func (r *Reader) RenderSection(guideSlug, sectionSlug string) (template.HTML, error) {
	path := filepath.Join(r.guidesDir, guideSlug+".md")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("oracleguide: read guide %q: %w", guideSlug, err)
	}
	body, ok := section(string(data), sectionSlug)
	if !ok {
		return "", fmt.Errorf("oracleguide: guide %q has no section %q", guideSlug, sectionSlug)
	}
	var buf strings.Builder
	if err := markdown.Convert([]byte(body), &buf); err != nil {
		return "", fmt.Errorf("oracleguide: render guide %q section %q: %w", guideSlug, sectionSlug, err)
	}
	return template.HTML(buf.String()), nil
}

// section extracts the raw markdown body under "## slug" in doc, stopping at
// the next H2 heading. ok is false when no heading matches slug exactly.
func section(doc, slug string) (body string, ok bool) {
	marker := "## " + slug
	lines := strings.Split(doc, "\n")
	start := -1
	for i, ln := range lines {
		if ln == marker {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return "", false
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n")), true
}
