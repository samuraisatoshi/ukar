// Package extractor — typescript_extractor.go
// TypeScriptExtractor implements domainmap.Extractor for TypeScript and JavaScript
// source trees. Uses regex-based line scanning; no Node.js runtime required.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*TypeScriptExtractor)(nil)

var (
	tsClassRE  = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	tsIfaceRE  = regexp.MustCompile(`^(?:export\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	tsEnumRE   = regexp.MustCompile(`^(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	tsFuncRE   = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	tsTypeRE   = regexp.MustCompile(`^(?:export\s+)?type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*[=<]`)
	tsImportRE = regexp.MustCompile(`^import\s+(?:type\s+)?.*\bfrom\s+['"]([^'"]+)['"]`)

	// Inheritance: extends X / implements Y, Z after the class name.
	tsExtendsRE    = regexp.MustCompile(`\bextends\s+([A-Za-z_$][A-Za-z0-9_$<>,\s]*)(?:\s+implements|\s*\{|$)`)
	tsImplementsRE = regexp.MustCompile(`\bimplements\s+([A-Za-z_$][A-Za-z0-9_$<>,\s]*)(?:\s*\{|$)`)
)

var tsExts = map[string]bool{
	".ts": true, ".tsx": true, ".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".vue": true,
}

// TypeScriptExtractor analyses TypeScript and JavaScript source files.
type TypeScriptExtractor struct{}

// NewTypeScriptExtractor returns a ready-to-use TypeScriptExtractor.
func NewTypeScriptExtractor() *TypeScriptExtractor { return &TypeScriptExtractor{} }

// Extract implements domainmap.Extractor.
func (e *TypeScriptExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, tsExts, opts.IgnorePatterns, func(path string) error {
		return extractTSFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("typescript extractor: %w", err)
	}
	return r.result, nil
}

func extractTSFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, raw string) {
		if m := tsClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitTSInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := tsIfaceRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindInterface, name, mod, path, lineNum)
			emitTSInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := tsEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := tsFuncRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := tsTypeRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := tsImportRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

// emitTSInheritance parses extends/implements clauses on a class or interface line.
func emitTSInheritance(r *regexRun, fromFQN, mod, line string) {
	if m := tsExtendsRE.FindStringSubmatch(line); m != nil {
		for _, base := range splitInheritanceList(strings.TrimSpace(m[1])) {
			r.addRelation(fromFQN, fqnFor(mod, base), domainmap.RelationKindEmbeds, 0.7)
		}
	}
	if m := tsImplementsRE.FindStringSubmatch(line); m != nil {
		for _, iface := range splitInheritanceList(strings.TrimSpace(m[1])) {
			r.addRelation(fromFQN, fqnFor(mod, iface), domainmap.RelationKindImplements, 0.7)
		}
	}
}
