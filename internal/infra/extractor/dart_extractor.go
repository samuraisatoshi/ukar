// Package extractor — dart_extractor.go
// DartExtractor implements domainmap.Extractor for Dart source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*DartExtractor)(nil)

var (
	dartClassRE      = regexp.MustCompile(`^(?:abstract\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	dartMixinRE      = regexp.MustCompile(`^mixin\s+([A-Za-z_][A-Za-z0-9_]*)`)
	dartEnumRE       = regexp.MustCompile(`^enum\s+([A-Za-z_][A-Za-z0-9_]*)`)
	dartFuncRE       = regexp.MustCompile(`^(?:Future<[^>]+>|Stream<[^>]+>|[A-Za-z_][A-Za-z0-9_<>?]*)\s+([A-Za-z_][A-Za-z0-9_]*)\s*[(<]`)
	dartImportSingleRE = regexp.MustCompile(`^import\s+'([^']+)'`)
	dartImportDoubleRE = regexp.MustCompile(`^import\s+"([^"]+)"`)

	dartExtendsRE    = regexp.MustCompile(`\bextends\s+([A-Za-z_][A-Za-z0-9_]*)`)
	dartImplementsRE = regexp.MustCompile(`\bimplements\s+([A-Za-z_][A-Za-z0-9_,\s]*)(?:\bwith\b|\{|$)`)
	dartWithRE       = regexp.MustCompile(`\bwith\s+([A-Za-z_][A-Za-z0-9_,\s]*)(?:\{|$)`)
)

var dartExts = map[string]bool{".dart": true}

// DartExtractor analyses Dart source files.
type DartExtractor struct{}

// NewDartExtractor returns a ready-to-use DartExtractor.
func NewDartExtractor() *DartExtractor { return &DartExtractor{} }

// Extract implements domainmap.Extractor.
func (e *DartExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, dartExts, opts.IgnorePatterns, func(path string) error {
		return extractDartFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("dart extractor: %w", err)
	}
	return r.result, nil
}

func extractDartFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := dartClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitDartInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := dartMixinRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := dartEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := dartFuncRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			// Avoid re-matching class/enum/mixin names (already handled above).
			if strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "enum ") || strings.HasPrefix(trimmed, "mixin ") {
				return
			}
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := dartImportSingleRE.FindStringSubmatch(trimmed); m != nil {
			r.addRelation(mod+".#module", m[1], domainmap.RelationKindImports, 0.6)
			return
		}
		if m := dartImportDoubleRE.FindStringSubmatch(trimmed); m != nil {
			r.addRelation(mod+".#module", m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

func emitDartInheritance(r *regexRun, fromFQN, mod, line string) {
	if m := dartExtendsRE.FindStringSubmatch(line); m != nil {
		r.addRelation(fromFQN, fqnFor(mod, m[1]), domainmap.RelationKindEmbeds, 0.8)
	}
	if m := dartImplementsRE.FindStringSubmatch(line); m != nil {
		for _, iface := range splitInheritanceList(m[1]) {
			r.addRelation(fromFQN, fqnFor(mod, iface), domainmap.RelationKindImplements, 0.7)
		}
	}
	if m := dartWithRE.FindStringSubmatch(line); m != nil {
		for _, mixin := range splitInheritanceList(m[1]) {
			r.addRelation(fromFQN, fqnFor(mod, mixin), domainmap.RelationKindEmbeds, 0.6)
		}
	}
}
