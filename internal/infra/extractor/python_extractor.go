// Package extractor — python_extractor.go
// PythonExtractor implements domainmap.Extractor for Python source trees.
// Uses regex-based line scanning; no Python runtime required.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*PythonExtractor)(nil)

var (
	pyClassRE      = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)(?:\(([^)]*)\))?`)
	pyDefRE        = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyImportFromRE = regexp.MustCompile(`^from\s+([\w.]+)\s+import\s+(.+)$`)
	pyImportRE     = regexp.MustCompile(`^import\s+([\w.,\s]+)$`)
)

var pyExts = map[string]bool{".py": true}

// PythonExtractor analyses Python source files in a directory tree.
type PythonExtractor struct{}

// NewPythonExtractor returns a ready-to-use PythonExtractor.
func NewPythonExtractor() *PythonExtractor { return &PythonExtractor{} }

// Extract implements domainmap.Extractor.
func (e *PythonExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, pyExts, opts.IgnorePatterns, func(path string) error {
		return extractPyFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("python extractor: %w", err)
	}
	return r.result, nil
}

// extractPyFile scans a single Python file for entities and relations.
func extractPyFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)
	var currentClass string // name of current top-level class, empty if none

	return scanFileLines(path, func(lineNum int, trimmed, raw string) {
		// Detect top-level vs indented context from the raw line.
		isIndented := len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t')

		if m := pyClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			if !isIndented {
				currentClass = name
			}
			// Inheritance: all bases use RelationKindEmbeds (Python has no explicit implements)
			if len(m) > 2 && m[2] != "" {
				for _, base := range splitInheritanceList(m[2]) {
					if base != "object" && base != "" {
						baseFQN := fqnFor(mod, base)
						r.addRelation(fqn, baseFQN, domainmap.RelationKindEmbeds, 0.7)
					}
				}
			}
			return
		}

		if m := pyDefRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			if isIndented && currentClass != "" {
				// Method on the current class.
				classFQN := fqnFor(mod, currentClass)
				fqn := classFQN + "." + name
				r.addEntity(fqn, domainmap.EntityKindMethod, name, mod, path, lineNum)
			} else {
				fqn := fqnFor(mod, name)
				r.addEntity(fqn, domainmap.EntityKindFunc, name, mod, path, lineNum)
				if !isIndented {
					currentClass = "" // reset: we're back at top-level
				}
			}
			return
		}

		// Import relations — from x import y / import x
		if m := pyImportFromRE.FindStringSubmatch(trimmed); m != nil {
			imp := strings.TrimSpace(m[1])
			// File-level FQN for import source (module "file" entity).
			srcFQN := mod + ".#module"
			tgtFQN := imp
			r.addRelation(srcFQN, tgtFQN, domainmap.RelationKindImports, 0.6)
			return
		}
		if m := pyImportRE.FindStringSubmatch(trimmed); m != nil {
			for _, imp := range strings.Split(m[1], ",") {
				imp = strings.TrimSpace(imp)
				if imp != "" {
					srcFQN := mod + ".#module"
					r.addRelation(srcFQN, imp, domainmap.RelationKindImports, 0.6)
				}
			}
		}
	})
}
