//go:build cgo

// Package extractor — c_ts_extractor.go
// CTSFileExtractor: per-file C extraction via go-tree-sitter.
// Implements domainmap.FileExtractor following the graphify two-pass pattern.
//
// Two-pass graphify pattern:
//  Pass 1 — definitions: struct/enum/function/include → EXTRACTED
//  Pass 2 — call graph: call_expression → INFERRED
package extractor

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	ctslang "github.com/smacker/go-tree-sitter/c"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*CTSFileExtractor)(nil)

// CTSFileExtractor parses a single C source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
// C has no methods or imports — every function is top-level and headers are
// tracked as import edges keyed by their include path.
type CTSFileExtractor struct{}

// NewCTSFileExtractor returns a ready-to-use CTSFileExtractor.
func NewCTSFileExtractor() *CTSFileExtractor { return &CTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *CTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, ctslang.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("c_ts: parse %s: %w", path, err)
	}
	run := newCTSRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// ctsRun — per-file extraction state
// ---------------------------------------------------------------------------

type ctsRun struct {
	path        string
	source      []byte
	workspaceID string
	mod         string // module identifier (path sans extension)
	entities    map[string]domainmap.CodeEntity
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
}

func newCTSRun(path string, source []byte, workspaceID string) *ctsRun {
	return &ctsRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         tsModuleID(path),
		entities:    make(map[string]domainmap.CodeEntity),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// pass1 walks the AST extracting struct/enum/function/include definitions.
func (r *ctsRun) pass1(root *sitter.Node) { r.walkDef(root) }

// pass2 walks the AST extracting call_expression edges.
func (r *ctsRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions
// ---------------------------------------------------------------------------

func (r *ctsRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "preproc_include":
		r.handleInclude(n)
		return
	case "struct_specifier":
		r.handleStruct(n)
	case "enum_specifier":
		r.handleEnum(n)
	case "function_definition":
		r.handleFunc(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

func (r *ctsRun) handleStruct(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	structName := name.Content(r.source)
	fqn := r.mod + "." + structName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, structName, r.mod, r.path, line, endLine)
	r.addRel(fqn, r.mod, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
}

func (r *ctsRun) handleEnum(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	enumName := name.Content(r.source)
	fqn := r.mod + "." + enumName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindType, enumName, r.mod, r.path, line, endLine)
	r.addRel(fqn, r.mod, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
}

// handleFunc extracts a top-level function_definition. C has no methods, so
// every function becomes an EntityKindFunc regardless of context.
func (r *ctsRun) handleFunc(n *sitter.Node) {
	declarator := n.ChildByFieldName("declarator")
	if declarator == nil {
		return
	}
	nameNode := unwrapDeclarator(declarator)
	if nameNode == nil {
		return
	}
	funcName := nameNode.Content(r.source)
	fqn := r.mod + "." + funcName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, r.mod, r.path, line, endLine)
}

// unwrapDeclarator descends through pointer_declarator wrappers (for
// pointer-returning functions, e.g. `char *foo(...)`) until it finds the
// function_declarator, then returns its "declarator" field — the identifier
// holding the function name.
func unwrapDeclarator(n *sitter.Node) *sitter.Node {
	for n != nil && n.Type() == "pointer_declarator" {
		n = n.ChildByFieldName("declarator")
	}
	if n == nil || n.Type() != "function_declarator" {
		return nil
	}
	return n.ChildByFieldName("declarator")
}

// handleInclude extracts the header path from a preproc_include, stripping
// the surrounding quotes (local header) or angle brackets (system header).
func (r *ctsRun) handleInclude(n *sitter.Node) {
	pathNode := n.ChildByFieldName("path")
	if pathNode == nil {
		return
	}
	header := ctsUnwrapHeaderPath(pathNode.Content(r.source))
	if header == "" {
		return
	}
	r.addRel(r.mod, header, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
}

// ctsUnwrapHeaderPath strips the delimiters from a preproc_include path token,
// handling both string_literal ("foo.h") and system_lib_string (<stdio.h>) forms.
func ctsUnwrapHeaderPath(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '"' && last == '"') || (first == '<' && last == '>') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *ctsRun) walkCalls(n *sitter.Node) {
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

func (r *ctsRun) handleCall(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	switch fn.Type() {
	case "identifier":
		callee = r.mod + "." + fn.Content(r.source)
	case "field_expression":
		obj := fn.ChildByFieldName("argument")
		field := fn.ChildByFieldName("field")
		if obj == nil || field == nil {
			return
		}
		callee = r.mod + "." + obj.Content(r.source) + "." + field.Content(r.source)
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
// and returns its FQN.
func (r *ctsRun) enclosingFunc(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "function_definition" {
			declarator := cur.ChildByFieldName("declarator")
			if declarator == nil {
				return ""
			}
			nameNode := unwrapDeclarator(declarator)
			if nameNode == nil {
				return ""
			}
			return r.mod + "." + nameNode.Content(r.source)
		}
		cur = cur.Parent()
	}
	return ""
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *ctsRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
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

func (r *ctsRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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
func (r *ctsRun) finalize() domainmap.ExtractResult {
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
