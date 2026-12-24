// Package extractor — rust_extractor.go
// RustExtractor implements domainmap.Extractor for Rust source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*RustExtractor)(nil)

var (
	rsStructRE = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rsEnumRE   = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?enum\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rsTraitRE  = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?trait\s+([A-Za-z_][A-Za-z0-9_]*)`)
	// Group 1 = trait name (optional), Group 2 = type name.
	rsImplRE = regexp.MustCompile(`^impl(?:<[^>]+>)?\s+(?:([A-Za-z_][A-Za-z0-9_:<>]*)?\s+for\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	rsFnRE   = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*[<(]`)
	rsUseRE  = regexp.MustCompile(`^use\s+([\w:]+(?:::\{[^}]*\})?)`)
)

var rsExts = map[string]bool{".rs": true}

// RustExtractor analyses Rust source files.
type RustExtractor struct{}

// NewRustExtractor returns a ready-to-use RustExtractor.
func NewRustExtractor() *RustExtractor { return &RustExtractor{} }

// Extract implements domainmap.Extractor.
func (e *RustExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, rsExts, opts.IgnorePatterns, func(path string) error {
		return extractRsFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("rust extractor: %w", err)
	}
	return r.result, nil
}

func extractRsFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := rsStructRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindStruct, name, mod, path, lineNum)
			return
		}
		if m := rsEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := rsTraitRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindInterface, name, mod, path, lineNum)
			return
		}
		if m := rsImplRE.FindStringSubmatch(trimmed); m != nil {
			traitName := m[1]
			typeName := m[2]
			if typeName != "" && traitName != "" {
				// impl Trait for Type → implements relation.
				typeFQN := fqnFor(mod, typeName)
				traitFQN := fqnFor(mod, traitName)
				r.addRelation(typeFQN, traitFQN, domainmap.RelationKindImplements, 0.8)
			}
			return
		}
		if m := rsFnRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := rsUseRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}
