//go:build cgo

// Package extractor — py_ts_extractor.go
// PyTSFileExtractor: per-file Python extraction via go-tree-sitter (CGO).
// Implements domainmap.FileExtractor following the graphify two-pass pattern.
//
// Two-pass graphify pattern:
//  Pass 1 — definitions: class/function/method/import → EXTRACTED
//  Pass 2 — call graph: call → INFERRED
package extractor

import (
	"context"
	"fmt"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/python"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*PyTSFileExtractor)(nil)

// PyTSFileExtractor parses a single Python source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
// Runs entirely on the tree-sitter grammar; no Python runtime is required.
type PyTSFileExtractor struct{}

// NewPyTSFileExtractor returns a ready-to-use PyTSFileExtractor.
func NewPyTSFileExtractor() *PyTSFileExtractor { return &PyTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *PyTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, python.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("py_ts: parse %s: %w", path, err)
	}
	run := newPyRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// pyRun — per-file extraction state
// ---------------------------------------------------------------------------

type pyRun struct {
	path        string
	source      []byte
	workspaceID string
	mod         string // module identifier (path sans extension)
	entities    map[string]domainmap.CodeEntity
	imports     map[string]string // alias → import module path
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
}

func newPyRun(path string, source []byte, workspaceID string) *pyRun {
	return &pyRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         tsModuleID(path),
		entities:    make(map[string]domainmap.CodeEntity),
		imports:     make(map[string]string),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// pass1 walks the AST extracting class/function/import definitions.
func (r *pyRun) pass1(root *sitter.Node) { r.walkDef(root) }

// pass2 walks the AST extracting call edges.
func (r *pyRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions
// ---------------------------------------------------------------------------

func (r *pyRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "import_statement":
		r.handleImport(n)
		return
	case "import_from_statement":
		r.handleImportFrom(n)
		return
	case "decorated_definition":
		if inner := r.decoratedInner(n); inner != nil {
			r.walkDef(inner)
		}
		return
	case "class_definition":
		r.handleClass(n)
		return // handleClass recurses the body itself
	case "function_definition":
		r.handleFunc(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

// decoratedInner unwraps a decorated_definition to its class/function node.
func (r *pyRun) decoratedInner(n *sitter.Node) *sitter.Node {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "class_definition" || c.Type() == "function_definition" {
			return c
		}
	}
	return nil
}

func (r *pyRun) handleImport(n *sitter.Node) {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		item := n.NamedChild(i)
		switch item.Type() {
		case "dotted_name":
			modPath := item.Content(r.source)
			r.imports[modPath] = modPath
			r.addRel(r.mod, modPath, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
		case "aliased_import":
			name := item.ChildByFieldName("name")
			alias := item.ChildByFieldName("alias")
			if name == nil || alias == nil {
				continue
			}
			modPath := name.Content(r.source)
			r.imports[alias.Content(r.source)] = modPath
			r.addRel(r.mod, modPath, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
		}
	}
}

func (r *pyRun) handleImportFrom(n *sitter.Node) {
	moduleNode := n.ChildByFieldName("module_name")
	if moduleNode == nil {
		return
	}
	modulePath := moduleNode.Content(r.source)
	relative := moduleNode.Type() == "relative_import"

	for i := 0; i < int(n.NamedChildCount()); i++ {
		item := n.NamedChild(i)
		if item == moduleNode {
			continue
		}
		switch item.Type() {
		case "dotted_name":
			r.imports[item.Content(r.source)] = modulePath
		case "aliased_import":
			name := item.ChildByFieldName("name")
			alias := item.ChildByFieldName("alias")
			if name == nil || alias == nil {
				continue
			}
			r.imports[alias.Content(r.source)] = modulePath
		}
	}

	if !relative {
		r.addRel(r.mod, modulePath, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
	}
}

func (r *pyRun) handleClass(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	className := name.Content(r.source)
	fqn := r.mod + "." + className
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, className, r.mod, r.path, line, endLine)

	r.handleBases(n, fqn)

	body := n.ChildByFieldName("body")
	if body != nil {
		for i := 0; i < int(body.NamedChildCount()); i++ {
			r.walkDef(body.NamedChild(i))
		}
	}
}

// handleBases emits RelationKindEmbeds edges for identifier base classes found
// in the class_definition's argument_list (superclasses field).
func (r *pyRun) handleBases(n *sitter.Node, fromFQN string) {
	bases := n.ChildByFieldName("superclasses")
	if bases == nil {
		return
	}
	for i := 0; i < int(bases.NamedChildCount()); i++ {
		c := bases.NamedChild(i)
		if c.Type() != "identifier" {
			continue
		}
		base := c.Content(r.source)
		r.addRel(fromFQN, r.mod+"."+base, domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
	}
}

func (r *pyRun) handleFunc(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	funcName := name.Content(r.source)
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1

	if classNode, ok := r.isMethod(n); ok {
		classFQN := r.classFQN(classNode)
		fqn := classFQN + "." + funcName
		r.addEntity(fqn, domainmap.EntityKindMethod, funcName, r.mod, r.path, line, endLine)
		r.addRel(fqn, classFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
		return
	}

	fqn := r.mod + "." + funcName
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, r.mod, r.path, line, endLine)
}

// isMethod reports whether function_definition n is a direct member of a
// class body: n.Parent() is "block" (optionally through a decorated_definition
// wrapper) and that block's parent is "class_definition". Returns the owning
// class_definition node on success.
func (r *pyRun) isMethod(n *sitter.Node) (*sitter.Node, bool) {
	parent := n.Parent()
	if parent != nil && parent.Type() == "decorated_definition" {
		parent = parent.Parent()
	}
	if parent == nil || parent.Type() != "block" {
		return nil, false
	}
	grandparent := parent.Parent()
	if grandparent == nil || grandparent.Type() != "class_definition" {
		return nil, false
	}
	return grandparent, true
}

func (r *pyRun) classFQN(classNode *sitter.Node) string {
	name := classNode.ChildByFieldName("name")
	if name == nil {
		return r.mod
	}
	return r.mod + "." + name.Content(r.source)
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *pyRun) walkCalls(n *sitter.Node) {
	if n == nil {
		return
	}
	if n.Type() == "call" {
		r.handleCall(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkCalls(n.NamedChild(i))
	}
}

func (r *pyRun) handleCall(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	switch fn.Type() {
	case "attribute":
		obj := fn.ChildByFieldName("object")
		attr := fn.ChildByFieldName("attribute")
		if obj == nil || attr == nil {
			return
		}
		alias := obj.Content(r.source)
		method := attr.Content(r.source)
		if importSrc, ok := r.imports[alias]; ok {
			callee = importSrc + "." + method
		} else {
			callee = r.mod + "." + alias + "." + method
		}
	case "identifier":
		callee = r.mod + "." + fn.Content(r.source)
	default:
		return
	}

	caller := r.enclosingDef(n)
	if caller == "" || callee == "" || caller == callee {
		return
	}
	r.addRel(caller, callee, domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
}

// enclosingDef climbs the parent chain to find the nearest function_definition
// or class_definition and returns its FQN (method-aware via isMethod).
func (r *pyRun) enclosingDef(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		switch cur.Type() {
		case "function_definition":
			name := cur.ChildByFieldName("name")
			if name == nil {
				return ""
			}
			funcName := name.Content(r.source)
			if classNode, ok := r.isMethod(cur); ok {
				return r.classFQN(classNode) + "." + funcName
			}
			return r.mod + "." + funcName
		case "class_definition":
			return r.classFQN(cur)
		}
		cur = cur.Parent()
	}
	return ""
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *pyRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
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

func (r *pyRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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
func (r *pyRun) finalize() domainmap.ExtractResult {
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
