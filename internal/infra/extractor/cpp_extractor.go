// Package extractor — cpp_extractor.go
// CppExtractor implements domainmap.Extractor for C++ source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.Extractor = (*CppExtractor)(nil)

const CppLanguage = "cpp"

var (
	cppClassRE     = regexp.MustCompile(`^(?:template\s*<[^>]*>\s*)?class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	cppStructRE    = regexp.MustCompile(`^(?:template\s*<[^>]*>\s*)?struct\s+([A-Za-z_][A-Za-z0-9_]*)`)
	cppEnumRE      = regexp.MustCompile(`^enum(?:\s+class)?\s+([A-Za-z_][A-Za-z0-9_]*)`)
	cppNamespaceRE = regexp.MustCompile(`^namespace\s+([A-Za-z_][A-Za-z0-9_]*)`)
	cppFuncRE      = regexp.MustCompile(`^(?:(?:inline|static|virtual|explicit|constexpr|noexcept)\s+)*[A-Za-z_*][A-Za-z0-9_<>:*&\s]+\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	cppIncludeRE   = regexp.MustCompile(`^#include\s+[<"]([^>"]+)[>"]`)
	cppAccessRE    = regexp.MustCompile(`\b(?:public|private|protected)\b`)
)

var cppExts = map[string]bool{".cpp": true, ".hpp": true, ".cc": true, ".hh": true}

type CppExtractor struct{}

func NewCppExtractor() *CppExtractor { return &CppExtractor{} }

func (e *CppExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, cppExts, opts.IgnorePatterns, func(path string) error {
		return extractCppFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("cpp extractor: %w", err)
	}
	return r.result, nil
}

func extractCppFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := cppClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitCppInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := cppStructRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			return
		}
		if m := cppEnumRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := cppNamespaceRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindType, name, mod, path, lineNum)
			return
		}
		if m := cppFuncRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := cppIncludeRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

func emitCppInheritance(r *regexRun, fromFQN, mod, line string) {
	_, after, ok := strings.Cut(line, ":")
	if !ok {
		return
	}
	rest := strings.TrimSpace(after)
	if idx := strings.IndexByte(rest, '{'); idx != -1 {
		rest = strings.TrimSpace(rest[:idx])
	}
	if rest == "" {
		return
	}
	first := true
	for _, token := range splitInheritanceList(rest) {
		token = strings.TrimSpace(cppAccessRE.ReplaceAllString(token, ""))
		if token == "" {
			continue
		}
		if first {
			r.addRelation(fromFQN, fqnFor(mod, token), domainmap.RelationKindEmbeds, 0.8)
			first = false
		} else {
			r.addRelation(fromFQN, fqnFor(mod, token), domainmap.RelationKindImplements, 0.7)
		}
	}
}
