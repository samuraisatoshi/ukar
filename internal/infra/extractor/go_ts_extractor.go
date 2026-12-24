//go:build cgo

// Package extractor — go_ts_extractor.go
// GoTSFileExtractor: per-file Go extraction via go-tree-sitter (CGO).
// Implements domainmap.FileExtractor; used as a lightweight fallback when the
// full Go toolchain (go/packages) is unavailable. GoExtractor is preferred.
//
// Two-pass graphify pattern (mirrors github.com/Graphify-Labs/graphify):
//  Pass 1 — definitions: package, imports, types, functions, methods → EXTRACTED
//  Pass 2 — call graph: call_expression → INFERRED
package extractor

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/golang"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*GoTSFileExtractor)(nil)

// GoTSFileExtractor parses a single Go source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type GoTSFileExtractor struct{}

// NewGoTSFileExtractor returns a ready-to-use GoTSFileExtractor.
func NewGoTSFileExtractor() *GoTSFileExtractor { return &GoTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *GoTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, golang.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("go_ts: parse %s: %w", path, err)
	}
	run := newGoTSRun(path, source, workspaceID)
	run.pkg = run.readPkg(root)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// goTSRun — per-file extraction state
// ---------------------------------------------------------------------------

type goTSRun struct {
	path        string
	source      []byte
	workspaceID string
	pkg         string
	entities    map[string]domainmap.CodeEntity // keyed by FQN
	imports     map[string]string              // alias → importPath (unquoted)
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
}

func newGoTSRun(path string, source []byte, workspaceID string) *goTSRun {
	return &goTSRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		entities:    make(map[string]domainmap.CodeEntity),
		imports:     make(map[string]string),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

// readPkg returns the declared package name by finding the package_clause node.
func (r *goTSRun) readPkg(root *sitter.Node) string {
	for i := 0; i < int(root.NamedChildCount()); i++ {
		child := root.NamedChild(i)
		if child.Type() != "package_clause" {
			continue
		}
		for j := 0; j < int(child.NamedChildCount()); j++ {
			n := child.NamedChild(j)
			if n.Type() == "package_identifier" {
				return n.Content(r.source)
			}
		}
	}
	return "main"
}

// pass1 walks the AST extracting type/function/import definitions.
func (r *goTSRun) pass1(root *sitter.Node) { r.walkNode(root, r.handleDef) }

// pass2 walks the AST extracting call_expression edges.
func (r *goTSRun) pass2(root *sitter.Node) { r.walkNode(root, r.handleCall) }

// walkNode performs a full recursive pre-order walk, calling fn on every named node.
func (r *goTSRun) walkNode(n *sitter.Node, fn func(*sitter.Node)) {
	if n == nil {
		return
	}
	fn(n)
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkNode(n.NamedChild(i), fn)
	}
}

// ---------------------------------------------------------------------------
// Pass 1 — definitions
// ---------------------------------------------------------------------------

func (r *goTSRun) handleDef(n *sitter.Node) {
	switch n.Type() {
	case "import_declaration":
		r.handleImport(n)
	case "function_declaration":
		r.handleFunc(n)
	case "method_declaration":
		r.handleMethod(n)
	case "type_declaration":
		r.handleTypeDecl(n)
	}
}

func (r *goTSRun) handleImport(n *sitter.Node) {
	r.walkNode(n, func(child *sitter.Node) {
		if child.Type() != "import_spec" {
			return
		}
		path := child.ChildByFieldName("path")
		if path == nil {
			return
		}
		importPath := goUnquote(path.Content(r.source))
		alias := goImportAlias(child, r.source, importPath)
		r.imports[alias] = importPath

		if !goIsStdlib(importPath) {
			pkgFQN := importPath
			r.addEntity(pkgFQN, domainmap.EntityKindPackage, goLastSegment(importPath), importPath, "", 0)
			from := r.pkg + "." + goLastSegment(r.path)
			r.addRel(from, pkgFQN, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
		}
	})
}

func (r *goTSRun) handleFunc(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	if name == nil {
		return
	}
	funcName := name.Content(r.source)
	fqn := r.pkg + "." + funcName
	line := int(n.StartPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, r.pkg, r.path, line)
}

func (r *goTSRun) handleMethod(n *sitter.Node) {
	name := n.ChildByFieldName("name")
	recv := n.ChildByFieldName("receiver")
	if name == nil || recv == nil {
		return
	}
	methodName := name.Content(r.source)
	recvType := goReceiverType(recv, r.source)
	fqn := r.pkg + "." + recvType + "." + methodName
	line := int(n.StartPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindMethod, methodName, r.pkg, r.path, line)

	// references edge: method → receiver type
	typeFQN := r.pkg + "." + recvType
	if _, ok := r.entities[typeFQN]; ok {
		r.addRel(fqn, typeFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
	}
}

func (r *goTSRun) handleTypeDecl(n *sitter.Node) {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		spec := n.NamedChild(i)
		if spec.Type() != "type_spec" {
			continue
		}
		name := spec.ChildByFieldName("name")
		if name == nil {
			continue
		}
		typeName := name.Content(r.source)
		fqn := r.pkg + "." + typeName
		line := int(spec.StartPoint().Row) + 1
		r.addEntity(fqn, goTypeKind(spec), typeName, r.pkg, r.path, line)
	}
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *goTSRun) handleCall(n *sitter.Node) {
	if n.Type() != "call_expression" {
		return
	}
	fn := n.ChildByFieldName("function")
	if fn == nil {
		return
	}

	var callee string
	knownExternal := false
	switch fn.Type() {
	case "selector_expression":
		operand := fn.ChildByFieldName("operand")
		field := fn.ChildByFieldName("field")
		if operand == nil || field == nil {
			return
		}
		alias := operand.Content(r.source)
		method := field.Content(r.source)
		if importPath, ok := r.imports[alias]; ok {
			callee = importPath + "." + method
			knownExternal = true // derived from explicit import — never stdlib
		} else {
			callee = r.pkg + "." + alias + "." + method
		}
	case "identifier":
		callee = r.pkg + "." + fn.Content(r.source)
	default:
		return
	}

	caller := r.enclosingFunc(n)
	if caller == "" || callee == "" || caller == callee {
		return
	}
	// only apply stdlib filter when callee is NOT from a known import
	if !knownExternal {
		if _, ok := r.entities[callee]; !ok && goIsStdlibFQN(callee) {
			return
		}
	}
	r.addRel(caller, callee, domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
}

// enclosingFunc walks parent chain to find the nearest function or method FQN.
func (r *goTSRun) enclosingFunc(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		switch cur.Type() {
		case "function_declaration":
			if name := cur.ChildByFieldName("name"); name != nil {
				return r.pkg + "." + name.Content(r.source)
			}
		case "method_declaration":
			name := cur.ChildByFieldName("name")
			recv := cur.ChildByFieldName("receiver")
			if name != nil && recv != nil {
				return r.pkg + "." + goReceiverType(recv, r.source) + "." + name.Content(r.source)
			}
		}
		cur = cur.Parent()
	}
	return ""
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *goTSRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line int) {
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
	r.entities[fqn] = e
}

func (r *goTSRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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

// finalize drops isolated nodes (degree-zero in the relation graph) and returns
// the assembled ExtractResult.
func (r *goTSRun) finalize() domainmap.ExtractResult {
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

func goUnquote(s string) string {
	return strings.Trim(s, `"`)
}

func goLastSegment(p string) string {
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

func goImportAlias(spec *sitter.Node, src []byte, importPath string) string {
	if name := spec.ChildByFieldName("name"); name != nil {
		n := name.Content(src)
		if n != "." && n != "_" {
			return n
		}
	}
	return goLastSegment(importPath)
}

func goReceiverType(recv *sitter.Node, src []byte) string {
	for i := 0; i < int(recv.NamedChildCount()); i++ {
		param := recv.NamedChild(i)
		if param.Type() != "parameter_declaration" {
			continue
		}
		typ := param.ChildByFieldName("type")
		if typ == nil {
			continue
		}
		raw := strings.TrimSpace(typ.Content(src))
		raw = strings.TrimPrefix(raw, "*") // strip pointer
		if idx := strings.Index(raw, "["); idx >= 0 {
			raw = raw[:idx] // strip generics
		}
		return strings.TrimSpace(raw)
	}
	return "Unknown"
}

func goTypeKind(spec *sitter.Node) domainmap.EntityKind {
	for i := 0; i < int(spec.NamedChildCount()); i++ {
		switch spec.NamedChild(i).Type() {
		case "interface_type":
			return domainmap.EntityKindInterface
		case "struct_type":
			return domainmap.EntityKindStruct
		}
	}
	return domainmap.EntityKindType
}

// goIsStdlib reports whether an import path is a stdlib package.
// Heuristic: first path segment contains no dot (e.g. "fmt", "net/http").
func goIsStdlib(importPath string) bool {
	first := strings.SplitN(importPath, "/", 2)[0]
	return !strings.Contains(first, ".")
}

// goIsStdlibFQN reports whether a callee FQN resolves to stdlib.
func goIsStdlibFQN(fqn string) bool {
	parts := strings.SplitN(fqn, ".", 2)
	if len(parts) == 0 {
		return false
	}
	return !strings.Contains(parts[0], "/") && !strings.Contains(parts[0], ".")
}
