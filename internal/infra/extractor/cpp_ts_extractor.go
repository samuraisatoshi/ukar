//go:build cgo

// Package extractor — cpp_ts_extractor.go
// CppTSFileExtractor: per-file C++ extraction via go-tree-sitter.
//
// Two-pass graphify pattern:
//  Pass 1 — definitions: namespace/class/struct/function/include → EXTRACTED
//  Pass 2 — call graph: call_expression → INFERRED
package extractor

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	cpplang "github.com/smacker/go-tree-sitter/cpp"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*CppTSFileExtractor)(nil)

// CppTSFileExtractor parses a single C++ source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type CppTSFileExtractor struct{}

// NewCppTSFileExtractor returns a ready-to-use CppTSFileExtractor.
func NewCppTSFileExtractor() *CppTSFileExtractor { return &CppTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *CppTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, cpplang.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("cpp_ts: parse %s: %w", path, err)
	}
	run := newCppTSRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// cppTSRun — per-file extraction state
// ---------------------------------------------------------------------------

type cppTSRun struct {
	path        string
	source      []byte
	workspaceID string
	mod         string // module identifier (path sans extension)
	entities    map[string]domainmap.CodeEntity
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
}

func newCppTSRun(path string, source []byte, workspaceID string) *cppTSRun {
	return &cppTSRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         tsModuleID(path),
		entities:    make(map[string]domainmap.CodeEntity),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// pass1 walks the AST extracting definitions. mod carries the current
// namespace-prefixed module id, seeded with the file-level module id.
func (r *cppTSRun) pass1(root *sitter.Node) { r.walkDef(root, r.mod) }

// pass2 walks the AST extracting call_expression edges.
func (r *cppTSRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions (recursive, namespace + class aware)
// ---------------------------------------------------------------------------

func (r *cppTSRun) walkDef(n *sitter.Node, mod string) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "preproc_include":
		r.handleInclude(n, mod)
		return
	case "namespace_definition":
		r.handleNamespace(n, mod)
		return
	case "class_specifier", "struct_specifier":
		r.handleClassOrStruct(n, mod)
		return // handleClassOrStruct recurses the body itself
	case "function_definition":
		r.handleFunc(n, mod)
		return
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i), mod)
	}
}

// handleInclude extracts the header path from a preproc_include and emits an
// imports edge from the current module to it.
func (r *cppTSRun) handleInclude(n *sitter.Node, mod string) {
	pathNode := n.ChildByFieldName("path")
	if pathNode == nil {
		return
	}
	header := strings.Trim(pathNode.Content(r.source), "\"<>")
	if header == "" {
		return
	}
	r.addRel(mod, header, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
}

// handleNamespace prefixes mod with the namespace name (when present) and
// recurses into the namespace body under the prefixed scope. No entity is
// emitted for the namespace itself — it only shapes descendant FQNs.
func (r *cppTSRun) handleNamespace(n *sitter.Node, mod string) {
	nsMod := mod
	if name := n.ChildByFieldName("name"); name != nil {
		nsMod = mod + "." + name.Content(r.source)
	}
	body := n.ChildByFieldName("body")
	if body == nil {
		return
	}
	for i := 0; i < int(body.NamedChildCount()); i++ {
		r.walkDef(body.NamedChild(i), nsMod)
	}
}

func (r *cppTSRun) handleClassOrStruct(n *sitter.Node, mod string) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	className := name.Content(r.source)
	fqn := mod + "." + className
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, className, r.mod, r.path, line, endLine)

	r.handleBaseClause(n, fqn, mod)

	body := n.ChildByFieldName("body")
	if body != nil {
		for i := 0; i < int(body.NamedChildCount()); i++ {
			r.walkDef(body.NamedChild(i), mod)
		}
	}
}

// handleBaseClause emits RelationKindEmbeds for the first base class and
// RelationKindImplements for any additional bases found in a base_clause.
func (r *cppTSRun) handleBaseClause(classNode *sitter.Node, fromFQN, mod string) {
	var baseClause *sitter.Node
	for i := 0; i < int(classNode.NamedChildCount()); i++ {
		if c := classNode.NamedChild(i); c.Type() == "base_clause" {
			baseClause = c
			break
		}
	}
	if baseClause == nil {
		return
	}
	first := true
	for i := 0; i < int(baseClause.NamedChildCount()); i++ {
		c := baseClause.NamedChild(i)
		if c.Type() != "type_identifier" {
			continue
		}
		toFQN := mod + "." + c.Content(r.source)
		if first {
			r.addRel(fromFQN, toFQN, domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
			first = false
			continue
		}
		r.addRel(fromFQN, toFQN, domainmap.RelationKindImplements, domainmap.ConfidenceExtracted)
	}
}

func (r *cppTSRun) handleFunc(n *sitter.Node, mod string) {
	fqn, name, isMethod, classFQN := r.funcFQN(n, mod)
	if fqn == "" {
		return
	}
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	if isMethod {
		r.addEntity(fqn, domainmap.EntityKindMethod, name, r.mod, r.path, line, endLine)
		r.addRel(fqn, classFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
		return
	}
	r.addEntity(fqn, domainmap.EntityKindFunc, name, r.mod, r.path, line, endLine)
}

// funcFQN resolves a function_definition's FQN under the given mod scope.
// A qualified_identifier declarator (Ns::method / Class::method) always
// yields a method; a bare identifier is a method only when lexically nested
// inside a class/struct body (cppEnclosingClass), otherwise a free function.
func (r *cppTSRun) funcFQN(fnDef *sitter.Node, mod string) (fqn, name string, isMethod bool, classFQN string) {
	declarator := fnDef.ChildByFieldName("declarator")
	if declarator == nil {
		return "", "", false, ""
	}
	nameNode := cppUnwrapDeclarator(declarator)
	if nameNode == nil {
		return "", "", false, ""
	}
	switch nameNode.Type() {
	case "qualified_identifier":
		scope := nameNode.ChildByFieldName("scope")
		nm := nameNode.ChildByFieldName("name")
		if scope == nil || nm == nil {
			return "", "", false, ""
		}
		name = nm.Content(r.source)
		classFQN = mod + "." + cppQualifiedToFQN(scope.Content(r.source))
		return classFQN + "." + name, name, true, classFQN
	case "identifier", "field_identifier":
		name = nameNode.Content(r.source)
		if cf := cppEnclosingClass(fnDef, r.source, mod); cf != "" {
			return cf + "." + name, name, true, cf
		}
		return mod + "." + name, name, false, ""
	default:
		return "", "", false, ""
	}
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *cppTSRun) walkCalls(n *sitter.Node) {
	if n == nil {
		return
	}
	if n.Type() == "call_expression" {
		r.handleCall(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkCalls(n.NamedChild(i))
	}
}

func (r *cppTSRun) handleCall(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	switch fn.Type() {
	case "identifier":
		callee = r.enclosingMod(n) + "." + fn.Content(r.source)
	case "field_expression":
		obj := fn.ChildByFieldName("argument")
		field := fn.ChildByFieldName("field")
		if obj == nil || field == nil {
			return
		}
		callee = r.enclosingMod(n) + "." + obj.Content(r.source) + "." + field.Content(r.source)
	case "qualified_identifier":
		scope := fn.ChildByFieldName("scope")
		name := fn.ChildByFieldName("name")
		if scope == nil || name == nil {
			return
		}
		callee = cppQualifiedToFQN(scope.Content(r.source)) + "." + name.Content(r.source)
	default:
		return
	}

	caller := r.enclosingFunc(n)
	if caller == "" || callee == "" || caller == callee {
		return
	}
	r.addRel(caller, callee, domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
}

// enclosingFunc climbs the parent chain to find the nearest function_definition
// and resolves its FQN under its own namespace scope.
func (r *cppTSRun) enclosingFunc(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "function_definition" {
			fqn, _, _, _ := r.funcFQN(cur, r.enclosingMod(cur))
			return fqn
		}
		cur = cur.Parent()
	}
	return ""
}

// enclosingMod climbs the parent chain collecting namespace_definition names
// (root-to-leaf order) and returns the file module id prefixed by them.
func (r *cppTSRun) enclosingMod(n *sitter.Node) string {
	var parts []string
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "namespace_definition" {
			if name := cur.ChildByFieldName("name"); name != nil {
				parts = append([]string{name.Content(r.source)}, parts...)
			}
		}
		cur = cur.Parent()
	}
	mod := r.mod
	for _, p := range parts {
		mod += "." + p
	}
	return mod
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *cppTSRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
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

func (r *cppTSRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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
func (r *cppTSRun) finalize() domainmap.ExtractResult {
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

// cppUnwrapDeclarator descends through pointer_declarator/reference_declarator
// wrappers to the underlying function_declarator, returning its declarator
// field (an identifier or qualified_identifier naming the function).
func cppUnwrapDeclarator(n *sitter.Node) *sitter.Node {
	cur := n
	for cur != nil {
		switch cur.Type() {
		case "function_declarator":
			return cur.ChildByFieldName("declarator")
		case "pointer_declarator", "reference_declarator":
			cur = cur.ChildByFieldName("declarator")
		default:
			return nil
		}
	}
	return nil
}

// cppEnclosingClass climbs upward from a function_definition node to find the
// nearest field_declaration_list body of a class_specifier/struct_specifier
// and returns its FQN under mod, or "" if the function is not a member.
func cppEnclosingClass(n *sitter.Node, source []byte, mod string) string {
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "field_declaration_list" {
			parent := cur.Parent()
			if parent != nil && (parent.Type() == "class_specifier" || parent.Type() == "struct_specifier") {
				if name := parent.ChildByFieldName("name"); name != nil {
					return mod + "." + name.Content(source)
				}
			}
			return ""
		}
		cur = cur.Parent()
	}
	return ""
}

// cppQualifiedToFQN converts a raw "A::B::C" scope token to dotted "A.B.C".
func cppQualifiedToFQN(s string) string {
	return strings.ReplaceAll(s, "::", ".")
}
