// Package extractor — regex_base.go
// Shared infrastructure for line-by-line, regex-based language extractors.
// All polyglot extractors (Python, TypeScript, Kotlin, Rust, Swift, Dart, C#)
// embed regexRun and delegate to the helpers here; only Go uses the AST loader.
package extractor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ── relKey ────────────────────────────────────────────────────────────────────

// relKey deduplicates directed relation edges across the polyglot extractors.
// Defined here (not duplicated from go_extractor.go) so the polyglot files can
// share a single type; the Go extractor keeps its own private copy.
type polyRelKey struct {
	from, to string
	kind     domainmap.RelationKind
}

// ── regexRun ─────────────────────────────────────────────────────────────────

// regexRun is the per-extraction accumulator shared by all regex-based extractors.
type regexRun struct {
	opts     domainmap.ExtractOptions
	result   domainmap.ExtractResult
	seenEnts map[string]struct{}
	seenRels map[polyRelKey]struct{}
}

func newRegexRun(opts domainmap.ExtractOptions) *regexRun {
	return &regexRun{
		opts:     opts,
		seenEnts: make(map[string]struct{}),
		seenRels: make(map[polyRelKey]struct{}),
	}
}

// addEntity appends e, deduplicating by FQN.
func (r *regexRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line int) {
	if fqn == "" {
		return
	}
	if _, seen := r.seenEnts[fqn]; seen {
		return
	}
	r.seenEnts[fqn] = struct{}{}
	ent, err := domainmap.NewCodeEntity(fqn, kind, name, pkg, file, line, r.opts.WorkspaceID, "", nil)
	if err != nil {
		return
	}
	r.result.Entities = append(r.result.Entities, ent)
}

// addRelation appends a relation, deduplicating by (from, to, kind).
func (r *regexRun) addRelation(from, to string, kind domainmap.RelationKind, conf float32) {
	if from == "" || to == "" {
		return
	}
	k := polyRelKey{from, to, kind}
	if _, seen := r.seenRels[k]; seen {
		return
	}
	r.seenRels[k] = struct{}{}
	rel, err := domainmap.NewRelation(from, to, kind, conf, nil)
	if err != nil {
		return
	}
	r.result.Relations = append(r.result.Relations, rel)
}

// ── FQN helpers ───────────────────────────────────────────────────────────────

// moduleForFile returns the relative path from root to file, without extension,
// using forward slashes. Used as the "package" equivalent for polyglot entities.
func moduleForFile(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		rel = file
	}
	rel = filepath.ToSlash(rel)
	if ext := filepath.Ext(rel); ext != "" {
		rel = rel[:len(rel)-len(ext)]
	}
	return rel
}

// fqnFor builds the FQN for a named entity within a module.
func fqnFor(module, name string) string {
	return module + "." + name
}

// ── File walker ───────────────────────────────────────────────────────────────

// polySkippedDirs is the set of directory names never descended into during
// polyglot extraction — the canonical baseline shared with the RAG workspace
// walker and the ignore-file generator (CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING).
var polySkippedDirs = domainmap.DefaultIgnoreDirs

// matchesIgnorePattern reports whether relPath matches any of the caller-supplied
// ignore patterns. Each pattern is tested first as a filepath.Match glob; if the
// pattern contains no special characters it additionally acts as a path prefix.
// relPath must use forward slashes (filepath.ToSlash applied before calling).
func matchesIgnorePattern(relPath string, patterns []string) bool {
	for _, p := range patterns {
		if p == "" {
			continue
		}
		p = strings.TrimRight(p, "/")
		// Glob match (supports *, ?, [...] per filepath.Match).
		if matched, _ := filepath.Match(p, relPath); matched {
			return true
		}
		// Prefix match: "vendor" should skip "vendor/foo/bar.go".
		if strings.HasPrefix(relPath, p+"/") || relPath == p {
			return true
		}
	}
	return false
}

// walkMatchingFiles walks root recursively and calls fn for every regular file
// whose extension (lower-cased) is in exts. Context cancellation is checked
// between directories. Unreadable directories are skipped silently.
// ignorePatterns augments polySkippedDirs: any path (relative to root) that
// matches an entry is excluded before fn is called.
func walkMatchingFiles(ctx context.Context, root string, exts map[string]bool, ignorePatterns []string, fn func(path string) error) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Compute path relative to root for ignore-pattern matching.
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if polySkippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			if len(ignorePatterns) > 0 && matchesIgnorePattern(rel, ignorePatterns) {
				return filepath.SkipDir
			}
			return nil
		}
		// Regular file: check ignore patterns before calling fn.
		if len(ignorePatterns) > 0 && matchesIgnorePattern(rel, ignorePatterns) {
			return nil
		}
		if exts[strings.ToLower(filepath.Ext(path))] {
			return fn(path)
		}
		return nil
	})
}

// ── Line scanner ──────────────────────────────────────────────────────────────

// maxScanLineBytes is the per-line buffer limit for the regex scanners.
// 1 MiB handles any realistic source file line. Files whose lines exceed this
// (minified JS bundles, auto-generated code) are silently skipped — they
// contain no extractable named entities worth indexing.
const maxScanLineBytes = 1 << 20 // 1 MiB

// scanFileLines opens path and calls fn for each line (1-based line number,
// trimmed content). The scanner buffer is set to maxScanLineBytes; any line
// exceeding that limit causes the file to be skipped (bufio.ErrTooLong is not
// propagated — it signals a minified/generated file). Other I/O errors are
// returned as-is.
func scanFileLines(path string, fn func(lineNum int, trimmed, raw string)) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("regex_base: open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, maxScanLineBytes), maxScanLineBytes)
	line := 0
	for scanner.Scan() {
		line++
		raw := scanner.Text()
		fn(line, strings.TrimSpace(raw), raw)
	}
	if err := scanner.Err(); errors.Is(err, bufio.ErrTooLong) {
		return nil // minified/generated file — nothing extractable, skip silently
	}
	return scanner.Err()
}

// ── Inheritance helpers ───────────────────────────────────────────────────────

// splitInheritanceList splits a comma-separated list of base types, trimming
// each entry and removing generic parameters (e.g. "Base<T>" → "Base").
func splitInheritanceList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if idx := strings.IndexAny(p, "<("); idx != -1 {
			p = strings.TrimSpace(p[:idx])
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
