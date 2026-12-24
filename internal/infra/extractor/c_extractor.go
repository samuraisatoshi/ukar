// Package extractor — c_extractor.go
// CExtractor implements domainmap.Extractor for C source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// CLanguage is the key used in CompositeExtractor
const CLanguage = "c"

var _ domainmap.Extractor = (*CExtractor)(nil)

var (
	cStructRE   = regexp.MustCompile(`^struct\s+([A-Za-z_][A-Za-z0-9_]*)\s*[{;]`)
	cEnumRE     = regexp.MustCompile(`^enum\s+([A-Za-z_][A-Za-z0-9_]*)\s*[{;]`)
	cTypedefRE  = regexp.MustCompile(`^typedef\b.+\s([A-Za-z_][A-Za-z0-9_]*)\s*;`)
	cFuncRE     = regexp.MustCompile(`^[A-Za-z_*][A-Za-z0-9_*\s]+\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	cIncludeRE  = regexp.MustCompile(`^#include\s+[<"]([^>"]+)[>"]`)
	cNonFuncRE  = regexp.MustCompile(`^(?:struct|enum|typedef|union|extern|static\s+struct|static\s+enum)\s`)
)

var cExts = map[string]bool{".c": true, ".h": true}

// CExtractor analyses C source files.
type CExtractor struct{}

// NewCExtractor returns a ready-to-use CExtractor.
func NewCExtractor() *CExtractor { return &CExtractor{} }

// Extract implements domainmap.Extractor.
func (e *CExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, cExts, opts.IgnorePatterns, func(path string) error {
		return extractCFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("c extractor: %w", err)
	}
	return r.result, nil
}

func extractCFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := cStructRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindStruct, name, mod, path, lineNum)
			return
		}
		if m := cEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := cTypedefRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := cIncludeRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
			return
		}
		if cNonFuncRE.MatchString(trimmed) {
			return
		}
		if m := cFuncRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			r.addEntity(fqnFor(mod, name), domainmap.EntityKindFunc, name, mod, path, lineNum)
		}
	})
}
