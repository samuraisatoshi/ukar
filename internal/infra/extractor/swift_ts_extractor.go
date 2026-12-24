//go:build cgo

// Package extractor — swift_ts_extractor.go
// SwiftTSFileExtractor: per-file Swift extraction via go-tree-sitter (CGO).
// Implements domainmap.FileExtractor following the graphify two-pass pattern.
//
// Two-pass graphify pattern:
//
//	Pass 1 — definitions: class/struct/protocol/enum/extension/func/import → EXTRACTED
//	Pass 2 — call graph: call_expression → INFERRED
//
// Swift grammar notes (go-tree-sitter):
//
//	class_declaration  — used for class, struct, enum AND extension
//	  declaration_kind field: [class|struct|enum|extension]
//	  name field:            type_identifier (class/struct/enum) or user_type (extension)
//	  body field:            class_body | enum_class_body
//	  inheritance_specifier children → inherits_from field → user_type → type_identifier
//	protocol_declaration — name field: type_identifier
//	function_declaration — name field: simple_identifier
//	import_declaration   — identifier child → simple_identifier chain
//	call_expression      — first child: navigation_expression or simple_identifier
//	navigation_expression:
//	  target field: simple_identifier (receiver)
//	  suffix field: navigation_suffix → suffix field: simple_identifier (method)
package extractor

import (
	"context"
	"fmt"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/swift"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*SwiftTSFileExtractor)(nil)

// SwiftTSFileExtractor parses a single Swift source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type SwiftTSFileExtractor struct{}

// NewSwiftTSFileExtractor returns a ready-to-use SwiftTSFileExtractor.
func NewSwiftTSFileExtractor() *SwiftTSFileExtractor { return &SwiftTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor.
func (e *SwiftTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	root, err := sitter.ParseCtx(context.Background(), source, swift.GetLanguage())
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("swift_ts: parse %s: %w", path, err)
	}
	run := newSwiftRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.finalize(), nil
}

// ---------------------------------------------------------------------------
// swiftRun — per-file extraction state
// ---------------------------------------------------------------------------

type swiftRun struct {
	path        string
	source      []byte
	workspaceID string
	mod         string // module identifier (path sans extension)
	currentType string // FQN of type being walked, for method scoping
	entities    map[string]domainmap.CodeEntity
	imports     map[string]string // identifier → import path
	relations   []domainmap.Relation
	seenRels    map[polyRelKey]struct{}
}

func newSwiftRun(path string, source []byte, workspaceID string) *swiftRun {
	return &swiftRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         tsModuleID(path),
		entities:    make(map[string]domainmap.CodeEntity),
		imports:     make(map[string]string),
		seenRels:    make(map[polyRelKey]struct{}),
	}
}

func (r *swiftRun) pass1(root *sitter.Node) { r.walkDef(root) }
func (r *swiftRun) pass2(root *sitter.Node) { r.walkCalls(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions
// ---------------------------------------------------------------------------

func (r *swiftRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "import_declaration":
		r.handleImport(n)
		return
	case "class_declaration":
		r.handleClassDecl(n)
		return
	case "protocol_declaration":
		r.handleProtocol(n)
		return
	case "function_declaration":
		r.handleFunc(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

func (r *swiftRun) handleImport(n *sitter.Node) {
	id := swFirstNamedChildOfType(n, "identifier")
	if id == nil {
		return
	}
	// identifier may have simple_identifier children or be a simple_identifier itself
	importPath := ""
	si := swFirstNamedChildOfType(id, "simple_identifier")
	if si != nil {
		importPath = si.Content(r.source)
	} else {
		importPath = id.Content(r.source)
	}
	if importPath == "" {
		return
	}
	r.imports[importPath] = importPath
	r.addRel(r.mod, importPath, domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
}

// handleClassDecl handles class, struct, enum, and extension declarations.
func (r *swiftRun) handleClassDecl(n *sitter.Node) {
	kindNode := n.ChildByFieldName("declaration_kind")
	nameNode := n.ChildByFieldName("name")
	bodyNode := n.ChildByFieldName("body")
	if kindNode == nil || nameNode == nil {
		return
	}

	kind := kindNode.Content(r.source)
	typeName := swTypeName(nameNode, r.source)
	if typeName == "" {
		return
	}

	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1

	switch kind {
	case "class":
		fqn := r.mod + "." + typeName
		r.addEntity(fqn, domainmap.EntityKindStruct, typeName, r.mod, r.path, line, endLine)
		r.handleInheritance(n, fqn)
		r.walkBody(bodyNode, fqn)
	case "struct":
		fqn := r.mod + "." + typeName
		r.addEntity(fqn, domainmap.EntityKindStruct, typeName, r.mod, r.path, line, endLine)
		r.handleInheritance(n, fqn)
		r.walkBody(bodyNode, fqn)
	case "enum":
		fqn := r.mod + "." + typeName
		r.addEntity(fqn, domainmap.EntityKindType, typeName, r.mod, r.path, line, endLine)
		r.walkBody(bodyNode, fqn)
	case "extension":
		// Extension adds methods to an existing type; no new entity, but scope methods.
		fqn := r.mod + "." + typeName
		r.walkBody(bodyNode, fqn)
	}
}

// handleInheritance emits Embeds/Implements edges from inheritance_specifier nodes.
// If the referenced type is a known protocol (EntityKindInterface in r.entities) it is
// classified as Implements regardless of position; otherwise the first conformance is
// treated as a superclass (Embeds) and subsequent ones as protocols (Implements).
func (r *swiftRun) handleInheritance(classNode *sitter.Node, fromFQN string) {
	first := true
	for i := 0; i < int(classNode.ChildCount()); i++ {
		c := classNode.Child(i)
		if c.Type() != "inheritance_specifier" {
			continue
		}
		inheritsFrom := c.ChildByFieldName("inherits_from")
		if inheritsFrom == nil {
			continue
		}
		base := swTypeName(inheritsFrom, r.source)
		if base == "" {
			continue
		}
		toFQN := r.mod + "." + base
		knownIface := false
		if ent, ok := r.entities[toFQN]; ok && ent.Kind == domainmap.EntityKindInterface {
			knownIface = true
		}
		if knownIface || !first {
			r.addRel(fromFQN, toFQN, domainmap.RelationKindImplements, domainmap.ConfidenceExtracted)
		} else {
			r.addRel(fromFQN, toFQN, domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
		}
		first = false
	}
}

func (r *swiftRun) handleProtocol(n *sitter.Node) {
	nameNode := n.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	protoName := nameNode.Content(r.source)
	fqn := r.mod + "." + protoName
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindInterface, protoName, r.mod, r.path, line, endLine)
	bodyNode := n.ChildByFieldName("body")
	r.walkBody(bodyNode, fqn)
}

func (r *swiftRun) handleFunc(n *sitter.Node) {
	nameNode := n.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	funcName := nameNode.Content(r.source)
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1

	if r.currentType != "" {
		fqn := r.currentType + "." + funcName
		r.addEntity(fqn, domainmap.EntityKindMethod, funcName, r.mod, r.path, line, endLine)
		r.addRel(fqn, r.currentType, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
		return
	}
	fqn := r.mod + "." + funcName
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, r.mod, r.path, line, endLine)
}

// walkBody recurses into a class_body, enum_class_body, or protocol_body
// with currentType set to the enclosing type's FQN.
func (r *swiftRun) walkBody(body *sitter.Node, typeFQN string) {
	if body == nil {
		return
	}
	prev := r.currentType
	r.currentType = typeFQN
	for i := 0; i < int(body.NamedChildCount()); i++ {
		r.walkDef(body.NamedChild(i))
	}
	r.currentType = prev
}

// ---------------------------------------------------------------------------
// Pass 2 — call edges (INFERRED)
// ---------------------------------------------------------------------------

func (r *swiftRun) walkCalls(n *sitter.Node) {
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

func (r *swiftRun) handleCall(n *sitter.Node) {
	if n.NamedChildCount() == 0 {
		return
	}
	callee := r.resolveCallee(n.NamedChild(0))
	if callee == "" {
		return
	}
	caller := r.enclosingDef(n)
	if caller == "" || caller == callee {
		return
	}
	r.addRel(caller, callee, domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
}

// resolveCallee resolves the callee FQN from the first child of a call_expression.
func (r *swiftRun) resolveCallee(first *sitter.Node) string {
	if first == nil {
		return ""
	}
	switch first.Type() {
	case "navigation_expression":
		target := first.ChildByFieldName("target")
		suffixNode := first.ChildByFieldName("suffix")
		if target == nil || suffixNode == nil {
			return ""
		}
		obj := target.Content(r.source)
		methodNode := suffixNode.ChildByFieldName("suffix")
		if methodNode == nil {
			return ""
		}
		method := methodNode.Content(r.source)
		if importSrc, ok := r.imports[obj]; ok {
			return importSrc + "." + method
		}
		return r.mod + "." + obj + "." + method
	case "simple_identifier":
		return r.mod + "." + first.Content(r.source)
	default:
		return ""
	}
}

// enclosingDef climbs the parent chain to find the nearest function_declaration
// and returns its FQN (method-aware).
func (r *swiftRun) enclosingDef(n *sitter.Node) string {
	cur := n.Parent()
	for cur != nil {
		if cur.Type() == "function_declaration" {
			nameNode := cur.ChildByFieldName("name")
			if nameNode == nil {
				return ""
			}
			funcName := nameNode.Content(r.source)
			classFQN := r.enclosingClassFQN(cur)
			if classFQN != "" {
				return classFQN + "." + funcName
			}
			return r.mod + "." + funcName
		}
		cur = cur.Parent()
	}
	return ""
}

// enclosingClassFQN walks up from a function_declaration to find the nearest
// enclosing class_declaration or protocol_declaration via its body node.
func (r *swiftRun) enclosingClassFQN(fn *sitter.Node) string {
	cur := fn.Parent()
	for cur != nil {
		switch cur.Type() {
		case "class_body", "protocol_body":
			parent := cur.Parent()
			if parent == nil {
				return ""
			}
			switch parent.Type() {
			case "class_declaration":
				nameNode := parent.ChildByFieldName("name")
				if nameNode == nil {
					return ""
				}
				return r.mod + "." + swTypeName(nameNode, r.source)
			case "protocol_declaration":
				nameNode := parent.ChildByFieldName("name")
				if nameNode == nil {
					return ""
				}
				return r.mod + "." + nameNode.Content(r.source)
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

func (r *swiftRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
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

func (r *swiftRun) addRel(from, to string, kind domainmap.RelationKind, conf float32) {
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

func (r *swiftRun) finalize() domainmap.ExtractResult {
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

// swTypeName extracts the plain type name from a Swift type node.
// Handles type_identifier directly or user_type → first type_identifier.
func swTypeName(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	switch n.Type() {
	case "type_identifier":
		return n.Content(src)
	case "user_type":
		ti := swFirstNamedChildOfType(n, "type_identifier")
		if ti != nil {
			return ti.Content(src)
		}
		return n.Content(src)
	default:
		return ""
	}
}

// swFirstNamedChildOfType returns the first named child of the given type, or nil.
func swFirstNamedChildOfType(n *sitter.Node, typ string) *sitter.Node {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == typ {
			return c
		}
	}
	return nil
}
