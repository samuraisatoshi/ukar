//go:build cgo

// Package extractor — ts_ts_extractor.go
// TSTSFileExtractor: per-file TypeScript/TSX extraction via go-tree-sitter.
// Implements domainmap.FileExtractor; replaces regex line-scanning with proper
// AST traversal using the tree-sitter TypeScript grammar.
//
// Two-pass graphify pattern:
//  Pass 1 — definitions: class/interface/function/type/enum/import → EXTRACTED
//  Pass 2 — call graph: call_expression → INFERRED
package extractor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	tstypescript "github.com/smacker/go-tree-sitter/typescript/typescript"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*TSTSFileExtractor)(nil)

// TSTSFileExtractor parses a single TypeScript/TSX source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type TSTSFileExtractor struct{}

// NewTSTSFileExtractor returns a ready-to-use TSTSFileExtractor.
func NewTSTSFileExtractor() *TSTSFileExtractor { return &TSTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor. For .vue single-file components the
// TypeScript/JS is inside <script> blocks (the rest is template/style HTML that would
// break the TS parse), so those are extracted and parsed per-block with a line offset
// back to the .vue file (CD-DOMAINMAP-TS-VUE).
func (e *TSTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	if strings.EqualFold(filepath.Ext(path), ".vue") {
		return e.extractVue(path, source, workspaceID)
	}
	root, err := sitter.ParseCtx(context.Background(), source, tstypescript.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("ts_ts: parse %s: %w", path, err)
	}
	run := newTSRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// tsRun — per-file extraction state
// ---------------------------------------------------------------------------

type tsRun struct {
	path        string
	source      []byte
	workspaceID string
	mod         string                        // module identifier (path sans extension)
	entities    map[string]domainmap.CodeEntity
	imports     map[string]string             // alias → importSource (unquoted)
	currentClass string                       // FQN of class being walked for methods
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
	lineOffset  int // added to entity lines so .vue <script> blocks map to the SFC file
}

func newTSRun(path string, source []byte, workspaceID string) *tsRun {
	mod := tsModuleID(path)
	return &tsRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         mod,
		entities:    make(map[string]domainmap.CodeEntity),
		imports:     make(map[string]string),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// tsModuleID derives a stable module identifier from the file path by stripping
// the extension and normalising to forward slashes.
func tsModuleID(path string) string {
	base := filepath.ToSlash(path)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	return base
}

// pass1 walks the AST extracting type/function/import definitions.
func (r *tsRun) pass1(root *sitter.Node) { r.walkDef(root) }

// pass2 walks the AST extracting call_expression edges.
func (r *tsRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions (recursive, class-aware)
// ---------------------------------------------------------------------------

func (r *tsRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "import_statement":
		r.handleTSImport(n)
		return // no children to recurse into for imports
	case "class_declaration", "abstract_class_declaration":
		r.handleClass(n)
		return // handleClass recurses the body itself
	case "interface_declaration":
		r.handleInterface(n)
		return
	case "function_declaration":
		r.handleTSFunc(n, r.mod, "")
	case "lexical_declaration", "variable_declaration":
		r.handleVarDecl(n)
	case "type_alias_declaration":
		r.handleTypeAlias(n)
	case "enum_declaration":
		r.handleEnum(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

func (r *tsRun) handleTSImport(n *sitter.Node) {
	// import_statement has field "source" = string node
	src := n.ChildByFieldName("source")
	if src == nil {
		return
	}
	importSrc := tsUnquote(src.Content(r.source))

	// Map specifiers to importSrc for call resolution
	r.walkNode2(n, func(child *sitter.Node) {
		switch child.Type() {
		case "import_specifier":
			name := child.ChildByFieldName("name")
			if name != nil {
				r.imports[name.Content(r.source)] = importSrc
			}
		case "namespace_import":
			// import * as ns from '...'
			for i := 0; i < int(child.NamedChildCount()); i++ {
				c := child.NamedChild(i)
				if c.Type() == "identifier" {
					r.imports[c.Content(r.source)] = importSrc
				}
			}
		case "identifier":
			// default import: import Foo from '...'
			if child.Parent() != nil && child.Parent().Type() == "import_clause" {
				r.imports[child.Content(r.source)] = importSrc
			}
		}
	})

	// Emit import relation only for non-relative modules
	if !strings.HasPrefix(importSrc, ".") {
		from := r.mod
		r.addRel(from, importSrc, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
	}
}

func (r *tsRun) handleClass(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	className := name.Content(r.source)
	fqn := r.mod + "." + className
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, className, r.mod, r.path, line, endLine)

	// Heritage: extends + implements
	r.handleHeritage(n, fqn)

	// Recurse body for method_definition
	prev := r.currentClass
	r.currentClass = fqn
	body := n.ChildByFieldName("body")
	if body != nil {
		for i := 0; i < int(body.NamedChildCount()); i++ {
			child := body.NamedChild(i)
			if child.Type() == "method_definition" {
				r.handleMethod2(child, fqn)
			}
		}
	}
	r.currentClass = prev
}

func (r *tsRun) handleHeritage(classNode *sitter.Node, fromFQN string) {
	r.walkNode2(classNode, func(child *sitter.Node) {
		switch child.Type() {
		case "extends_clause":
			// first named child is the base type
			for i := 0; i < int(child.NamedChildCount()); i++ {
				c := child.NamedChild(i)
				if c.Type() == "identifier" || c.Type() == "type_identifier" {
					base := c.Content(r.source)
					r.addRel(fromFQN, r.mod+"."+base, domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
					break
				}
			}
		case "implements_clause":
			for i := 0; i < int(child.NamedChildCount()); i++ {
				c := child.NamedChild(i)
				if c.Type() == "type_identifier" {
					iface := c.Content(r.source)
					r.addRel(fromFQN, r.mod+"."+iface, domainmap.RelationKindImplements, domainmap.ConfidenceExtracted)
				}
			}
		}
	})
}

func (r *tsRun) handleMethod2(n *sitter.Node, classFQN string) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	methodName := name.Content(r.source)
	if methodName == "constructor" {
		return // skip constructor — it's the class itself
	}
	fqn := classFQN + "." + methodName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindMethod, methodName, r.mod, r.path, line, endLine)
	r.addRel(fqn, classFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
}

func (r *tsRun) handleInterface(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	ifaceName := name.Content(r.source)
	fqn := r.mod + "." + ifaceName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindInterface, ifaceName, r.mod, r.path, line, endLine)
	r.handleHeritage(n, fqn)
}

func (r *tsRun) handleTSFunc(n *sitter.Node, mod, _ string) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	funcName := name.Content(r.source)
	fqn := mod + "." + funcName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, mod, r.path, line, endLine)
}

func (r *tsRun) handleTypeAlias(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	typeName := name.Content(r.source)
	fqn := r.mod + "." + typeName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindType, typeName, r.mod, r.path, line, endLine)
}

func (r *tsRun) handleEnum(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	enumName := name.Content(r.source)
	fqn := r.mod + "." + enumName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindType, enumName, r.mod, r.path, line, endLine)
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *tsRun) walkCalls(n *sitter.Node) {
	if n == nil {
		return
	}
	if n.Type() == "call_expression" {
		r.handleTSCall(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkCalls(n.NamedChild(i))
	}
}

func (r *tsRun) handleTSCall(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	switch fn.Type() {
	case "member_expression":
		obj := fn.ChildByFieldName("object")
		prop := fn.ChildByFieldName("property")
		if obj == nil || prop == nil {
			return
		}
		alias := obj.Content(r.source)
		method := prop.Content(r.source)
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

// enclosingDef climbs the parent chain to find the nearest named function/method/class.
// For method_definition, it further climbs to find the enclosing class_declaration.
func (r *tsRun) enclosingDef(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		switch cur.Type() {
		case "function_declaration":
			if name := cur.ChildByFieldName("name"); name != nil {
				return r.mod + "." + name.Content(r.source)
			}
		case "arrow_function", "function", "function_expression":
			// Anonymous function bound to a const or object property.
			if fqn := r.bindingFQN(cur); fqn != "" {
				return fqn
			}
			if name := cur.ChildByFieldName("name"); name != nil {
				return r.mod + "." + name.Content(r.source)
			}
		case "method_definition":
			if name := cur.ChildByFieldName("name"); name != nil {
				methodName := name.Content(r.source)
				if classFQN := r.enclosingClassFQN(cur); classFQN != "" {
					return classFQN + "." + methodName
				}
				if objFQN := r.bindingFQN(cur); objFQN != "" {
					return objFQN
				}
				return r.mod + "." + methodName
			}
		case "class_declaration", "abstract_class_declaration":
			if name := cur.ChildByFieldName("name"); name != nil {
				return r.mod + "." + name.Content(r.source)
			}
		}
		cur = cur.Parent()
	}
	return ""
}

// enclosingClassFQN walks upward from a method_definition node to find
// the nearest class_declaration and returns its FQN.
func (r *tsRun) enclosingClassFQN(method *sitter.Node) string {
	cur := method.Parent()
	for cur != nil {
		if cur.Type() == "class_body" {
			if parent := cur.Parent(); parent != nil {
				switch parent.Type() {
				case "class_declaration", "abstract_class_declaration":
					if name := parent.ChildByFieldName("name"); name != nil {
						return r.mod + "." + name.Content(r.source)
					}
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

func (r *tsRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
	if fqn == "" {
		return
	}
	if _, exists := r.entities[fqn]; exists {
		return
	}
	e, err := domainmap.NewCodeEntity(fqn, kind, name, pkg, file, line+r.lineOffset, r.workspaceID, "", nil)
	if err != nil {
		return
	}
	e.EndLine = endLine + r.lineOffset
	r.entities[fqn] = e
}

func (r *tsRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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
func (r *tsRun) finalize() domainmap.ExtractResult {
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
// Helpers
// ---------------------------------------------------------------------------

// walkNode2 is a breadth-first helper for specific node searches (no recursion depth).
func (r *tsRun) walkNode2(n *sitter.Node, fn func(*sitter.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkNode2(n.NamedChild(i), fn)
	}
}

// tsUnquote strips surrounding single or double quotes from a string literal.
func tsUnquote(s string) string {
	s = strings.Trim(s, `"'` + "`")
	return s
}
