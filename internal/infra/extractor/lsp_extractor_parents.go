// Package extractor — lsp_extractor_parents.go
// Language-specific parent-type extraction and cross-file FQN resolution
// for LSPExtractor's inheritance relation emission.
package extractor

import (
	"bufio"
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
)

// parentRef is an unresolved inheritance reference parsed from a declaration line.
type parentRef struct {
	name string
	kind domainmap.RelationKind
}

// isInheritableKind returns true for symbol kinds that can declare parent types.
func isInheritableKind(k lsp.SymbolKind) bool {
	switch k {
	case lsp.SymbolKindClass, lsp.SymbolKindInterface, lsp.SymbolKindStruct:
		return true
	}
	return false
}

// extractParentRefs parses a class/interface/struct declaration line to extract
// parent type names and their relation kind hint. Returns nil when no parents
// are found or the extension is unsupported.
func extractParentRefs(declLine, ext string) []parentRef {
	switch strings.ToLower(ext) {
	case ".ts", ".tsx", ".js", ".jsx":
		return tsParents(declLine)
	case ".kt", ".kts":
		return kotlinParents(declLine)
	case ".py":
		return pythonParents(declLine)
	case ".go":
		return goEmbedParents(declLine)
	}
	return nil
}

// ── TypeScript / JavaScript ───────────────────────────────────────────────────

var (
	reTSExtends    = regexp.MustCompile(`\bextends\s+(\w+)`)
	reTSImplements = regexp.MustCompile(`\bimplements\s+([\w,\s<>]+?)(?:\s*\{|$)`)
)

func tsParents(line string) []parentRef {
	var refs []parentRef
	if m := reTSExtends.FindStringSubmatch(line); m != nil {
		refs = append(refs, parentRef{name: m[1], kind: domainmap.RelationKindExtends})
	}
	if m := reTSImplements.FindStringSubmatch(line); m != nil {
		for _, name := range strings.Split(m[1], ",") {
			name = strings.TrimSpace(stripGeneric(name))
			if name != "" {
				refs = append(refs, parentRef{name: name, kind: domainmap.RelationKindImplements})
			}
		}
	}
	return refs
}

// stripGeneric removes a trailing <…> generic clause (e.g. "Foo<T>" → "Foo").
func stripGeneric(s string) string {
	if i := strings.Index(s, "<"); i > 0 {
		return s[:i]
	}
	return s
}

// ── Kotlin ────────────────────────────────────────────────────────────────────

// reKotlinSupers matches the supertype list after `:` in a Kotlin class declaration.
var reKotlinSupers = regexp.MustCompile(`:\s*([\w,\s()]+?)(?:\s*\{|$|\s+where\b)`)

func kotlinParents(line string) []parentRef {
	m := reKotlinSupers.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	var refs []parentRef
	for _, entry := range strings.Split(m[1], ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		// `: Bar()` — constructor call means class inheritance (extends).
		// `: Baz`   — no parens means interface implementation.
		name := entry
		kind := domainmap.RelationKindImplements
		if idx := strings.Index(entry, "("); idx > 0 {
			name = strings.TrimSpace(entry[:idx])
			kind = domainmap.RelationKindExtends
		}
		name = stripGeneric(name)
		if name != "" {
			refs = append(refs, parentRef{name: name, kind: kind})
		}
	}
	return refs
}

// ── Python ────────────────────────────────────────────────────────────────────

var rePyParents = regexp.MustCompile(`^class\s+\w+\s*\(([\w,\s]+?)\)\s*:`)

func pythonParents(line string) []parentRef {
	m := rePyParents.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return nil
	}
	var refs []parentRef
	for _, name := range strings.Split(m[1], ",") {
		name = strings.TrimSpace(name)
		if name != "" && name != "object" {
			// Python doesn't distinguish extends vs implements syntactically;
			// use RelationKindExtends as default — kindFromPreview refines it.
			refs = append(refs, parentRef{name: name, kind: domainmap.RelationKindExtends})
		}
	}
	return refs
}

// ── Go ────────────────────────────────────────────────────────────────────────

// reGoInterfaceEmbeds matches single-line interface type declarations that embed
// other interfaces: `type Foo interface { Bar; Baz }`.
var reGoInterfaceEmbeds = regexp.MustCompile(`^type\s+\w+\s+interface\s*\{([^}]+)\}`)

func goEmbedParents(line string) []parentRef {
	m := reGoInterfaceEmbeds.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return nil
	}
	var refs []parentRef
	for _, name := range strings.Split(m[1], ";") {
		name = strings.TrimSpace(name)
		if name != "" {
			refs = append(refs, parentRef{name: name, kind: domainmap.RelationKindEmbeds})
		}
	}
	return refs
}

// ── Resolution ────────────────────────────────────────────────────────────────

// resolveInheritanceRelations calls GotoDefinition on the parent type to resolve
// its cross-file FQN, then emits a single Relation. When resolution fails the
// parent name is used as-is (same-package assumption). For Python parents, the
// definition preview is used to refine extends → implements when the parent is
// an abstract class / protocol.
func (e *LSPExtractor) resolveInheritanceRelations(
	ctx context.Context,
	p parentRef,
	childName, childPkg, filePath, workspaceID string,
) []domainmap.Relation {
	childFQN := buildFQN(childPkg, childName)
	parentFQN := buildFQN(childPkg, p.name) // default: assume same package
	kind := p.kind

	if e.gotoDef != nil {
		def, err := e.gotoDef(ctx, p.name, filePath)
		if err == nil && def.Found && def.Definition != nil {
			parentPkg := packageFromPath(def.Definition.File)
			parentFQN = buildFQN(parentPkg, p.name)
			// Refine kind from the definition preview for ambiguous cases.
			if kind == domainmap.RelationKindExtends {
				kind = kindFromPreview(def.Definition.Preview, kind)
			}
		}
	}

	return []domainmap.Relation{{
		From:        childFQN,
		To:          parentFQN,
		Kind:        kind,
		Confidence:  0.75,
		WorkspaceID: workspaceID,
	}}
}

// kindFromPreview refines a relation kind by inspecting the definition's preview
// line. If the parent looks like an interface/protocol/abstract, returns
// RelationKindImplements; otherwise returns fallback.
func kindFromPreview(preview string, fallback domainmap.RelationKind) domainmap.RelationKind {
	t := strings.ToLower(strings.TrimSpace(preview))
	if strings.Contains(t, "interface ") || strings.Contains(t, "interface{") ||
		strings.Contains(t, "protocol ") || strings.Contains(t, "protocol)") ||
		strings.Contains(t, "trait ") || strings.Contains(t, "abstract class ") {
		return domainmap.RelationKindImplements
	}
	return fallback
}

// readFileLines reads all lines of filePath; returns nil on error.
func readFileLines(filePath string) []string {
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

