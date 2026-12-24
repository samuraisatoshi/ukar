// Package extractor — csharp_extractor.go
// CSharpExtractor implements domainmap.Extractor for C# source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*CSharpExtractor)(nil)

var (
	csClassRE  = regexp.MustCompile(`^(?:public|internal|protected|private)(?:\s+(?:static|abstract|sealed|partial|readonly|unsafe|virtual|override|new|extern))*\s+(?:class|struct|record)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	csIfaceRE  = regexp.MustCompile(`^(?:public|internal|protected|private)(?:\s+(?:partial))*\s+interface\s+([A-Za-z_][A-Za-z0-9_]*)`)
	csMethodRE = regexp.MustCompile(`^(?:public|internal|protected|private)(?:\s+(?:static|abstract|virtual|override|sealed|new|async|extern|unsafe|partial|readonly))*\s+(?:[\w<>\[\]?,\s*]+\s+)+([A-Za-z_][A-Za-z0-9_]*)\s*[(<]`)
	csUsingRE  = regexp.MustCompile(`^using\s+(?:static\s+)?(?:\w+\s*=\s*)?([\w.]+)\s*;`)

	// Inheritance: colon after class name (possibly with generic parameters).
	csInheritRE = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(?:<[^>]*>)?\s*:\s*([^{]+)`)
)

var csExts = map[string]bool{".cs": true}

// CSharpExtractor analyses C# source files.
type CSharpExtractor struct{}

// NewCSharpExtractor returns a ready-to-use CSharpExtractor.
func NewCSharpExtractor() *CSharpExtractor { return &CSharpExtractor{} }

// Extract implements domainmap.Extractor.
func (e *CSharpExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, csExts, opts.IgnorePatterns, func(path string) error {
		return extractCSFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("csharp extractor: %w", err)
	}
	return r.result, nil
}

func extractCSFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := csClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitCSInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := csIfaceRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindInterface, name, mod, path, lineNum)
			return
		}
		if m := csMethodRE.FindStringSubmatch(trimmed); m != nil {
			// Avoid re-matching class/interface lines.
			if csClassRE.MatchString(trimmed) || csIfaceRE.MatchString(trimmed) {
				return
			}
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindMethod, name, mod, path, lineNum)
			return
		}
		if m := csUsingRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

// emitCSInheritance parses `class Foo : Base, IInterface1, IInterface2`.
// I-prefixed uppercase names are interfaces (implements); others are superclass (extends).
func emitCSInheritance(r *regexRun, fromFQN, mod, line string) {
	m := csInheritRE.FindStringSubmatch(line)
	if m == nil {
		return
	}
	for _, name := range splitInheritanceList(m[1]) {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		// Heuristic: name starts with 'I' followed by an uppercase letter → interface.
		if len(name) > 1 && name[0] == 'I' && name[1] >= 'A' && name[1] <= 'Z' {
			r.addRelation(fromFQN, fqnFor(mod, name), domainmap.RelationKindImplements, 0.8)
		} else {
			r.addRelation(fromFQN, fqnFor(mod, name), domainmap.RelationKindEmbeds, 0.8)
		}
	}
}
