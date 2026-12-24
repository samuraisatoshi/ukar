// Package extractor — makefile_extractor.go
// MakefileExtractor implements domainmap.Extractor for GNU Makefile files.
// Uses regex-based line scanning; no external tooling required.
// Extracts: targets (real and .PHONY), variables, includes.
package extractor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*MakefileExtractor)(nil)

var (
	// Target: "target-name:" at column 0. Allows trailing space, comment, or
	// end-of-line — but not "=" which would be a variable assignment.
	mkTargetRE = regexp.MustCompile(`^([A-Za-z0-9_./%-][A-Za-z0-9_./%-]*)\s*:(?:[^=]|$)`)

	// .PHONY declaration: ".PHONY: target1 target2 ..."
	mkPhonyRE = regexp.MustCompile(`^\.PHONY\s*:\s*(.+)`)

	// Variable assignment: VAR := / VAR = / VAR ?= / VAR +=
	mkVarRE = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(?::=|=|\?=|\+=)`)

	// Include directive: "include path" or "-include path"
	mkIncludeRE = regexp.MustCompile(`^-?include\s+(.+)`)
)

// isMakefileish reports whether name is a Makefile-family filename.
func isMakefileish(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "makefile", "gnumakefile", "bsdmakefile":
		return true
	}
	return strings.HasSuffix(lower, ".mk")
}

// MakefileExtractor analyses Makefile files in a directory tree.
type MakefileExtractor struct{}

// NewMakefileExtractor returns a ready-to-use MakefileExtractor.
func NewMakefileExtractor() *MakefileExtractor { return &MakefileExtractor{} }

// Extract implements domainmap.Extractor.
func (e *MakefileExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMakefiles(ctx, opts.Root, opts.IgnorePatterns, func(path string) error {
		return extractMakefileFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("makefile extractor: %w", err)
	}
	return r.result, nil
}

// walkMakefiles walks root and calls fn for every Makefile-family file.
func walkMakefiles(ctx context.Context, root string, ignorePatterns []string, fn func(string) error) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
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
		if len(ignorePatterns) > 0 && matchesIgnorePattern(rel, ignorePatterns) {
			return nil
		}
		if isMakefileish(d.Name()) {
			return fn(path)
		}
		return nil
	})
}

// extractMakefileFile scans a single Makefile for entities.
func extractMakefileFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)
	// Collect phony targets up-front from the whole file to mark them correctly.
	phony := collectPhonyTargets(path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		// Skip comments and recipe lines (indented with tab).
		if strings.HasPrefix(trimmed, "#") {
			return
		}

		// Variable assignment.
		if m := mkVarRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindVar, name, mod, path, lineNum)
			return
		}

		// Target definition.
		if m := mkTargetRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			// Skip special Make meta-targets.
			if strings.HasPrefix(name, ".") && name != ".DEFAULT" {
				return
			}
			fqn := fqnFor(mod, name)
			kind := domainmap.EntityKindFunc
			if phony[name] {
				kind = domainmap.EntityKindConst // .PHONY targets are symbolic, not file-producing
			}
			r.addEntity(fqn, kind, name, mod, path, lineNum)
			return
		}

		// Include directive → package relation.
		if m := mkIncludeRE.FindStringSubmatch(trimmed); m != nil {
			included := strings.TrimSpace(m[1])
			srcFQN := mod + ".#makefile"
			r.addRelation(srcFQN, included, domainmap.RelationKindImports, 0.6)
		}
	})
}

// collectPhonyTargets does a fast single-pass over the file to gather all
// target names declared via .PHONY lines.
func collectPhonyTargets(path string) map[string]bool {
	phony := make(map[string]bool)
	_ = scanFileLines(path, func(_ int, trimmed, _ string) {
		if m := mkPhonyRE.FindStringSubmatch(trimmed); m != nil {
			for _, t := range strings.Fields(m[1]) {
				phony[t] = true
			}
		}
	})
	return phony
}
