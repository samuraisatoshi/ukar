// Package extractor — kotlin_extractor.go
// KotlinExtractor implements domainmap.Extractor for Kotlin source trees.
package extractor

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*KotlinExtractor)(nil)

var (
	ktClassRE  = regexp.MustCompile(`^(?:(?:public|internal|open|abstract|data|sealed|enum|value|inner)\s+)*(?:class|object)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	ktIfaceRE  = regexp.MustCompile(`^(?:(?:public|internal)\s+)?(?:fun\s+)?interface\s+([A-Za-z_][A-Za-z0-9_]*)`)
	ktFunRE    = regexp.MustCompile(`^(?:(?:public|internal|private|protected|inline|override|suspend|open|abstract|operator|external|infix|tailrec|crossinline|noinline|reified)\s+)*fun\s+(?:<[^>]+>\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*[(<]`)
	ktImportRE = regexp.MustCompile(`^import\s+([\w.]+(?:\.\*)?)\s*$`)
)

var ktExts = map[string]bool{".kt": true, ".kts": true}

// KotlinExtractor analyses Kotlin source files.
type KotlinExtractor struct{}

// NewKotlinExtractor returns a ready-to-use KotlinExtractor.
func NewKotlinExtractor() *KotlinExtractor { return &KotlinExtractor{} }

// Extract implements domainmap.Extractor.
func (e *KotlinExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	r := newRegexRun(opts)
	err := walkMatchingFiles(ctx, opts.Root, ktExts, opts.IgnorePatterns, func(path string) error {
		return extractKtFile(r, path, opts.Root)
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("kotlin extractor: %w", err)
	}
	return r.result, nil
}

func extractKtFile(r *regexRun, path, root string) error {
	mod := moduleForFile(root, path)

	return scanFileLines(path, func(lineNum int, trimmed, _ string) {
		if m := ktClassRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindStruct, name, mod, path, lineNum)
			emitKtInheritance(r, fqn, mod, trimmed)
			return
		}
		if m := ktIfaceRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindInterface, name, mod, path, lineNum)
			return
		}
		if m := ktFunRE.FindStringSubmatch(trimmed); m != nil {
			name := m[1]
			fqn := fqnFor(mod, name)
			r.addEntity(fqn, domainmap.EntityKindFunc, name, mod, path, lineNum)
			return
		}
		if m := ktImportRE.FindStringSubmatch(trimmed); m != nil {
			src := mod + ".#module"
			r.addRelation(src, m[1], domainmap.RelationKindImports, 0.6)
		}
	})
}

// emitKtInheritance parses Kotlin inheritance: `class Foo(…) : Base(…), Iface1, Iface2`.
// Types followed by parentheses are superclass (extends); others are interfaces (implements).
func emitKtInheritance(r *regexRun, fromFQN, mod, line string) {
	// Find the colon that introduces the supertype list.
	colonIdx := strings.LastIndex(line, ":")
	if colonIdx < 0 {
		return
	}
	rest := strings.TrimSpace(line[colonIdx+1:])
	// Strip trailing `{` or `where` clause.
	if idx := strings.IndexAny(rest, "{"); idx != -1 {
		rest = strings.TrimSpace(rest[:idx])
	}
	if idx := strings.Index(rest, " where "); idx != -1 {
		rest = strings.TrimSpace(rest[:idx])
	}
	if rest == "" {
		return
	}
	for _, token := range splitInheritanceList(rest) {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		// If token has '(' → superclass (extends), otherwise interface (implements).
		if strings.Contains(token, "(") {
			base := token[:strings.Index(token, "(")]
			r.addRelation(fromFQN, fqnFor(mod, strings.TrimSpace(base)), domainmap.RelationKindEmbeds, 0.7)
		} else {
			r.addRelation(fromFQN, fqnFor(mod, token), domainmap.RelationKindImplements, 0.7)
		}
	}
}
