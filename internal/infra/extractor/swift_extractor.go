// Package extractor — swift_extractor.go
// SwiftExtractor implements domainmap.Extractor for Swift source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*SwiftExtractor)(nil)

const swiftMod = `(?:public|open|final|private|internal|fileprivate|package)\s+`

var (
	swClassRE  = regexp.MustCompile(`^(?:` + swiftMod + `)*class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	swStructRE = regexp.MustCompile(`^(?:` + swiftMod + `)*struct\s+([A-Za-z_][A-Za-z0-9_]*)`)
	swProtoRE  = regexp.MustCompile(`^(?:` + swiftMod + `)*protocol\s+([A-Za-z_][A-Za-z0-9_]*)`)
	swEnumRE   = regexp.MustCompile(`^(?:` + swiftMod + `)*enum\s+([A-Za-z_][A-Za-z0-9_]*)`)
	swFuncRE   = regexp.MustCompile(`^(?:` + swiftMod + `)*(?:override\s+|static\s+|class\s+|mutating\s+|nonmutating\s+)*func\s+([A-Za-z_][A-Za-z0-9_]*)\s*[(<]`)
	swImportRE = regexp.MustCompile(`^import\s+([A-Za-z_][A-Za-z0-9_.]*)\s*$`)
)

var swiftExts = map[string]bool{".swift": true}

// SwiftExtractor analyses Swift source files.
type SwiftExtractor struct{}

// NewSwiftExtractor returns a ready-to-use SwiftExtractor.
func NewSwiftExtractor() *SwiftExtractor { return &SwiftExtractor{} }

// Extract implements domainmap.Extractor.
func (e *SwiftExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, swiftExts, opts.IgnorePatterns, func(path string) error {
		return extractSwiftFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("swift extractor: %w", err)
	}
	return r.result, nil
}

func extractSwiftFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := swClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitSwiftInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := swStructRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitSwiftInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := swProtoRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindInterface, name, mod, path, lineNum)
			return
		}
		if m := swEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := swFuncRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := swImportRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

// emitSwiftInheritance parses `class Foo: Base, Proto1, Proto2 {`.
// First conformance = extends (for classes), rest = implements.
func emitSwiftInheritance(r *regexRun, fromFQN, mod, line string) {
	_, rest, found := strings.Cut(line, ":")
	if !found {
		return
	}
	if before, _, containsBrace := strings.Cut(rest, "{"); containsBrace {
		rest = before
	}
	conformances := splitInheritanceList(rest)
	for i, name := range conformances {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if i == 0 {
			// First type could be a superclass (no way to distinguish without type info).
			r.addRelation(fromFQN, fqnFor(mod, name), domainmap.RelationKindEmbeds, 0.7)
		} else {
			r.addRelation(fromFQN, fqnFor(mod, name), domainmap.RelationKindImplements, 0.7)
		}
	}
}
