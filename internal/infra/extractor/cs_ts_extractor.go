//go:build cgo

// Package extractor — cs_ts_extractor.go
// CSTSFileExtractor: per-file C# extraction via go-tree-sitter.
//
// Two-pass graphify pattern:
//  Pass 1 — definitions: namespace/class/interface/method/using → EXTRACTED
//  Pass 2 — call graph: invocation_expression → INFERRED
package extractor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/csharp"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*CSTSFileExtractor)(nil)

// CSTSFileExtractor parses a single C# source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type CSTSFileExtractor struct{}

// NewCSTSFileExtractor returns a ready-to-use CSTSFileExtractor.
func NewCSTSFileExtractor() *CSTSFileExtractor { return &CSTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *CSTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, csharp.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("cs_ts: parse %s: %w", path, err)
	}
	run := newCSRun(path, source, workspaceID)
	run.mod = run.readNamespace(root)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// csRun — per-file extraction state
// ---------------------------------------------------------------------------

type csRun struct {
	path         string
	source       []byte
	workspaceID  string
	mod          string // module identifier: file namespace, or path sans extension
	entities     map[string]domainmap.CodeEntity
	imports      map[string]string // using-alias → aliased namespace (`using X = Y.Z;`)
	currentClass string            // FQN of class being walked, for method scoping
	relations    []domainmap.Relation
	seenRels     map[polyRelKey]struct{}
}

func newCSRun(path string, source []byte, workspaceID string) *csRun {
	return &csRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		entities:    make(map[string]domainmap.CodeEntity),
		imports:     make(map[string]string),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// readNamespace returns the first top-level namespace_declaration's name, or
// falls back to a module id derived from the file path.
func (r *csRun) readNamespace(root *sitter.Node) string {
	for i := 0; i < int(root.NamedChildCount()); i++ {
		child := root.NamedChild(i)
		if child.Type() != "namespace_declaration" {
			continue
		}
		if name := child.ChildByFieldName("name"); name != nil {
			return name.Content(r.source)
		}
	}
	return csModuleID(r.path)
}

// csModuleID derives a stable module identifier from the file path by stripping
// the extension and normalising to forward slashes.
func csModuleID(path string) string {
	base := filepath.ToSlash(path)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	return base
}

// pass1 walks the AST extracting definitions.
func (r *csRun) pass1(root *sitter.Node) { r.walkDef(root) }

// pass2 walks the AST extracting invocation_expression edges.
func (r *csRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions (recursive, class-aware)
// ---------------------------------------------------------------------------

func (r *csRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "using_directive":
		r.handleUsing(n)
		return
	case "class_declaration":
		r.handleClass(n)
		return
	case "interface_declaration":
		r.handleInterface(n)
		return
	case "constructor_declaration":
		return // the constructor is the type itself — no separate entity
	case "method_declaration":
		r.handleMethod(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

// handleUsing extracts the imported namespace from a using_directive.
// Grammar quirk: for the alias form (`using Alias = My.Namespace;`) field
// "name" holds the alias identifier itself, while the imported namespace is
// an unfielded qualified_name/identifier child. The plain form (`using My.Namespace;`)
// has no "name" field at all — the namespace is the sole unfielded child.
func (r *csRun) handleUsing(n *sitter.Node) {
	aliasNode := n.ChildByFieldName("name")
	var target *sitter.Node
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c == aliasNode {
			continue
		}
		if c.Type() == "identifier" || c.Type() == "qualified_name" {
			target = c
			break
		}
	}
	if target == nil {
		return
	}
	imported := strings.TrimSpace(target.Content(r.source))
	if aliasNode != nil {
		r.imports[aliasNode.Content(r.source)] = imported
	}
	r.addRel(r.mod, imported, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
}

func (r *csRun) handleClass(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	className := name.Content(r.source)
	fqn := r.mod + "." + className
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, className, r.mod, r.path, line, endLine)

	r.handleBaseList(n, fqn)

	prev := r.currentClass
	r.currentClass = fqn
	body := n.ChildByFieldName("body")
	if body != nil {
		for i := 0; i < int(body.NamedChildCount()); i++ {
			r.walkDef(body.NamedChild(i))
		}
	}
	r.currentClass = prev
}

// handleBaseList classifies each entry of a class's base_list as inherited
// (RelationKindEmbeds) or implemented (RelationKindImplements), using the C#
// naming convention that interface names start with "I" + an uppercase letter.
func (r *csRun) handleBaseList(classNode *sitter.Node, fromFQN string) {
	for i := 0; i < int(classNode.NamedChildCount()); i++ {
		child := classNode.NamedChild(i)
		if child.Type() != "base_list" {
			continue
		}
		for j := 0; j < int(child.NamedChildCount()); j++ {
			baseName := csTypeName(child.NamedChild(j), r.source)
			if baseName == "" {
				continue
			}
			toFQN := r.mod + "." + baseName
			if csLooksLikeInterface(baseName) {
				r.addRel(fromFQN, toFQN, domainmap.RelationKindImplements, domainmap.ConfidenceExtracted)
			} else {
				r.addRel(fromFQN, toFQN, domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
			}
		}
	}
}

func (r *csRun) handleInterface(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	ifaceName := name.Content(r.source)
	fqn := r.mod + "." + ifaceName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindInterface, ifaceName, r.mod, r.path, line, endLine)
}

func (r *csRun) handleMethod(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	methodName := name.Content(r.source)
	classFQN := r.currentClass
	fqn := r.mod + "." + methodName
	if classFQN != "" {
		fqn = classFQN + "." + methodName
	}
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindMethod, methodName, r.mod, r.path, line, endLine)
	if classFQN != "" {
		r.addRel(fqn, classFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
	}
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *csRun) walkCalls(n *sitter.Node) {
	if n == nil {
		return
	}
	if n.Type() == "invocation_expression" {
		r.handleInvocation(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkCalls(n.NamedChild(i))
	}
}

func (r *csRun) handleInvocation(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	switch fn.Type() {
	case "member_access_expression":
		obj := fn.ChildByFieldName("expression")
		name := fn.ChildByFieldName("name")
		if obj == nil || name == nil {
			return
		}
		alias := obj.Content(r.source)
		method := name.Content(r.source)
		if ns, ok := r.imports[alias]; ok {
			callee = ns + "." + method
		} else {
			callee = r.mod + "." + alias + "." + method
		}
	case "identifier_name", "identifier":
		callee = r.mod + "." + fn.Content(r.source)
	default:
		return
	}

	caller := r.enclosingMethod(n)
	if caller == "" || callee == "" || caller == callee {
		return
	}
	r.addRel(caller, callee, domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
}

// enclosingMethod climbs the parent chain to find the nearest method_declaration
// and resolves its owning class via enclosingClassFQN.
func (r *csRun) enclosingMethod(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "method_declaration" {
			name := cur.ChildByFieldName("name")
			if name == nil {
				return ""
			}
			methodName := name.Content(r.source)
			classFQN := r.enclosingClassFQN(cur)
			if classFQN != "" {
				return classFQN + "." + methodName
			}
			return r.mod + "." + methodName
		}
		cur = cur.Parent()
	}
	return ""
}

// enclosingClassFQN walks upward from a method_declaration node to find the
// nearest class_declaration (via its declaration_list body) and returns its FQN.
func (r *csRun) enclosingClassFQN(method *sitter.Node) string {
	cur := method.Parent()
	for cur != nil {
		if cur.Type() == "declaration_list" {
			if parent := cur.Parent(); parent != nil && parent.Type() == "class_declaration" {
				if name := parent.ChildByFieldName("name"); name != nil {
					return r.mod + "." + name.Content(r.source)
				}
			}
			return ""
		}
		cur = cur.Parent()
	}
	return ""
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *csRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
	if fqn == "" {
		return
	}
	if _, exists := r.entities[fqn]; exists {
		return
	}
	e, err := domainmap.NewCodeEntity(fqn, kind, name, pkg, file, line, r.workspaceID, "", nil)
	if err != nil {
		return
	}
	e.EndLine = endLine
	r.entities[fqn] = e
}

func (r *csRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
	if from == "" || to == "" {
		return
	}
	k := polyRelKey{from, to, kind}
	if _, seen := r.seenRels[k]; seen {
		return
	}
	r.seenRels[k] = struct{}{}
	rel, err := domainmap.NewRelation(from, to, kind, conf, nil)
	if err != nil {
		return
	}
	rel.WorkspaceID = r.workspaceID
	r.relations = append(r.relations, rel)
}

// finalize removes isolated nodes and assembles the result.
func (r *csRun) finalize() domainmap.ExtractResult {
	connected := make(map[string]struct{}, len(r.relations)*2)
	for _, rel := range r.relations {
		connected[rel.From] = struct{}{}
		connected[rel.To] = struct{}{}
	}
	entities := make([]domainmap.CodeEntity, 0, len(connected))
	for fqn, ent := range r.entities {
		if _, ok := connected[fqn]; ok {
			entities = append(entities, ent)
		}
	}
	return domainmap.ExtractResult{Entities: entities, Relations: r.relations}
}

// ---------------------------------------------------------------------------
// Grammar helpers
// ---------------------------------------------------------------------------

// csTypeName extracts the plain type name from a base_list entry, unwrapping
// generic_name nodes to their base identifier.
func csTypeName(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "generic_name":
		if name := n.ChildByFieldName("name"); name != nil {
			return name.Content(src)
		}
		return n.Content(src)
	case "identifier", "qualified_name":
		return n.Content(src)
	default:
		return ""
	}
}

// csLooksLikeInterface applies the standard C# naming convention: interface
// names start with "I" followed by an uppercase letter (e.g. IDisposable).
func csLooksLikeInterface(name string) bool {
	if len(name) < 2 {
		return false
	}
	return name[0] == 'I' && name[1] >= 'A' && name[1] <= 'Z'
}
