//go:build cgo

// Package extractor — kotlin_ts_extractor.go: pass 1 of the Kotlin extractor, definitions and file facts.
// Grammar notes and design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import (
	"context"
	"fmt"
	"sort"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/kotlin"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion
var _ domainmap.FileExtractor = (*KotlinTSFileExtractor)(nil)

// KotlinTSFileExtractor parses a single Kotlin source file with go-tree-sitter.
// Safe for concurrent use — each ExtractFile call creates independent state.
type KotlinTSFileExtractor struct{}

// NewKotlinTSFileExtractor returns a ready-to-use KotlinTSFileExtractor.
func NewKotlinTSFileExtractor() *KotlinTSFileExtractor { return &KotlinTSFileExtractor{} }

// ExtractFile implements domainmap.FileExtractor. With only its own file in
// the table, a call into another file stays as written.
func (e *KotlinTSFileExtractor) ExtractFile(path string, source []byte, workspaceID string) (domainmap.ExtractResult, error) {
	facts, err := ktCollectFacts(path, source, workspaceID)
	if err != nil {
		return domainmap.ExtractResult{}, err
	}
	res, _ := ktResolve([]*ktFileFacts{facts}, workspaceID)
	return res, nil
}

// ktCollectFacts parses one file and returns what it contributes to its root.
func ktCollectFacts(path string, source []byte, workspaceID string) (*ktFileFacts, error) {
	root, err := sitter.ParseCtx(context.Background(), source, kotlin.GetLanguage())
	if err != nil {
		return nil, fmt.Errorf("kotlin_ts: parse %s: %w", path, err)
	}
	run := newKtRun(path, source, workspaceID)
	run.pass1(root)
	run.pass2(root)
	return run.facts, nil
}

// ---------------------------------------------------------------------------
// ktRun — per-file extraction state
// ---------------------------------------------------------------------------

type ktRun struct {
	path         string
	source       []byte
	workspaceID  string
	mod          string // module identifier (path sans extension)
	currentClass string // FQN of class being walked, for method scoping
	facts        *ktFileFacts
	seenRels     map[polyRelKey]struct{}
}

func newKtRun(path string, source []byte, workspaceID string) *ktRun {
	mod := tsModuleID(path)
	return &ktRun{
		path:        path,
		source:      source,
		workspaceID: workspaceID,
		mod:         mod,
		seenRels:    make(map[polyRelKey]struct{}),
		facts: &ktFileFacts{
			Path:     path,
			Mod:      mod,
			Members:  make(map[string]map[string]struct{}),
			Entities: make(map[string]domainmap.CodeEntity),
		},
	}
}

func (r *ktRun) pass1(root *sitter.Node) { r.walkDef(root) }

// ---------------------------------------------------------------------------
// Pass 1 — definitions
// ---------------------------------------------------------------------------

func (r *ktRun) walkDef(n *sitter.Node) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "package_header":
		if id := ktFirstNamedChildOfType(n, "identifier"); id != nil {
			r.facts.Pkg = strings.TrimSpace(id.Content(r.source))
		}
		return
	case "import_list":
		r.handleImportList(n)
		return
	case "class_declaration":
		r.handleClass(n)
		return
	case "object_declaration":
		r.handleObject(n)
		return
	case "function_declaration":
		r.handleFunc(n)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		r.walkDef(n.NamedChild(i))
	}
}

func (r *ktRun) handleImportList(n *sitter.Node) {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		child := n.NamedChild(i)
		if child.Type() == "import_header" {
			r.handleImport(child)
		}
	}
}

func (r *ktRun) handleImport(n *sitter.Node) {
	id := ktFirstNamedChildOfType(n, "identifier")
	if id == nil {
		return
	}
	imp := ktImportFact{Path: id.Content(r.source), Star: ktFirstNamedChildOfType(n, "wildcard_import") != nil}
	if aliasNode := ktFirstNamedChildOfType(n, "import_alias"); aliasNode != nil {
		if ti := ktFirstNamedChildOfType(aliasNode, "type_identifier"); ti != nil {
			imp.Alias = ti.Content(r.source)
		}
	}
	r.facts.Imports = append(r.facts.Imports, imp)
}

func (r *ktRun) handleClass(n *sitter.Node) {
	typeName := ktFirstNamedChildOfType(n, "type_identifier")
	if typeName == nil {
		return
	}
	name := typeName.Content(r.source)
	fqn := r.mod + "." + name
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1

	kind := domainmap.EntityKindStruct
	if ktIsInterface(n) {
		kind = domainmap.EntityKindInterface
	}
	r.addEntity(fqn, kind, name, r.mod, r.path, line, endLine)
	r.facts.Classes = append(r.facts.Classes, ktClassFact{FQN: fqn, Name: name})
	r.handleDelegationSpecifiers(n, fqn)
	r.walkClassBody(n, fqn)
}

func (r *ktRun) handleObject(n *sitter.Node) {
	typeName := ktFirstNamedChildOfType(n, "type_identifier")
	if typeName == nil {
		return
	}
	name := typeName.Content(r.source)
	fqn := r.mod + "." + name
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1
	r.addEntity(fqn, domainmap.EntityKindStruct, name, r.mod, r.path, line, endLine)
	r.facts.Classes = append(r.facts.Classes, ktClassFact{FQN: fqn, Name: name})
	r.walkClassBody(n, fqn)
}

func (r *ktRun) walkClassBody(n *sitter.Node, fqn string) {
	body := ktFirstNamedChildOfType(n, "class_body")
	if body == nil {
		return
	}
	prev := r.currentClass
	r.currentClass = fqn
	for i := 0; i < int(body.NamedChildCount()); i++ {
		r.walkDef(body.NamedChild(i))
	}
	r.currentClass = prev
}

// handleDelegationSpecifiers records the supertypes of a class: a constructor
// invocation is a superclass (Embeds), a bare type an interface (Implements).
func (r *ktRun) handleDelegationSpecifiers(classNode *sitter.Node, fromFQN string) {
	for i := 0; i < int(classNode.ChildCount()); i++ {
		c := classNode.Child(i)
		if c.Type() != "delegation_specifier" {
			continue
		}
		var ut *sitter.Node
		ctor := false
		if ci := ktFirstNamedChildOfType(c, "constructor_invocation"); ci != nil {
			ctor = true
			ut = ktFirstNamedChildOfType(ci, "user_type")
		} else {
			ut = ktFirstNamedChildOfType(c, "user_type")
		}
		if name := ktTypeName(ut, r.source); name != "" {
			r.facts.Supers = append(r.facts.Supers, ktSuperFact{From: fromFQN, Type: name, Ctor: ctor})
		}
	}
}

func (r *ktRun) handleFunc(n *sitter.Node) {
	nameNode := ktFuncName(n)
	if nameNode == nil {
		return
	}
	funcName := nameNode.Content(r.source)
	line := int(n.StartPoint().Row) + 1
	endLine := int(n.EndPoint().Row) + 1

	if r.currentClass != "" {
		fqn := r.currentClass + "." + funcName
		r.addEntity(fqn, domainmap.EntityKindMethod, funcName, r.mod, r.path, line, endLine)
		r.addDirect(fqn, r.currentClass, domainmap.RelationKindReferences)
		r.facts.addMember(r.currentClass, funcName)
		return
	}
	fqn := r.mod + "." + funcName
	r.addEntity(fqn, domainmap.EntityKindFunc, funcName, r.mod, r.path, line, endLine)
	r.facts.Funcs = append(r.facts.Funcs, funcName)
}

// ---------------------------------------------------------------------------
// Entity + relation helpers
// ---------------------------------------------------------------------------

func (r *ktRun) addEntity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
	if fqn == "" {
		return
	}
	if _, exists := r.facts.Entities[fqn]; exists {
		return
	}
	e, err := domainmap.NewCodeEntity(fqn, kind, name, pkg, file, line, r.workspaceID, "", nil)
	if err != nil {
		return
	}
	e.EndLine = endLine
	r.facts.Entities[fqn] = e
}

// addDirect records a relation whose both ends are known inside this file.
func (r *ktRun) addDirect(from, to string, kind domainmap.RelationKind) {
	if from == "" || to == "" {
		return
	}
	k := polyRelKey{from, to, kind}
	if _, seen := r.seenRels[k]; seen {
		return
	}
	r.seenRels[k] = struct{}{}
	rel, err := domainmap.NewRelation(from, to, kind, domainmap.ConfidenceExtracted, nil)
	if err != nil {
		return
	}
	r.facts.Direct = append(r.facts.Direct, rel)
}

// sortedEntityFQNs gives a deterministic order for a facts record's entities.
func (f *ktFileFacts) sortedEntityFQNs() []string {
	out := make([]string, 0, len(f.Entities))
	for fqn := range f.Entities {
		out = append(out, fqn)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// Grammar helpers
// ---------------------------------------------------------------------------

// ktIsInterface reports whether class_declaration n represents a Kotlin interface
// (first keyword token is `interface`, not `class`).
func ktIsInterface(n *sitter.Node) bool {
	for i := 0; i < int(n.ChildCount()); i++ {
		c := n.Child(i)
		switch c.Type() {
		case "interface":
			return true
		case "class":
			return false
		}
	}
	return false
}

// ktFuncName returns the simple_identifier node representing the function name,
// skipping any leading modifiers node.
func ktFuncName(n *sitter.Node) *sitter.Node {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "simple_identifier" {
			return c
		}
	}
	return nil
}

// ktFirstNamedChildOfType returns the first named child of the given type, or nil.
func ktFirstNamedChildOfType(n *sitter.Node, typ string) *sitter.Node {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == typ {
			return c
		}
	}
	return nil
}

// ktTypeName returns the name of a user_type (or a nullable one) as written,
// without generic arguments; other type shapes (function types) give "".
func ktTypeName(n *sitter.Node, src []byte) string {
	if n != nil && n.Type() == "nullable_type" {
		n = ktFirstNamedChildOfType(n, "user_type")
	}
	if n == nil || n.Type() != "user_type" {
		return ""
	}
	s := n.Content(src)
	if i := strings.IndexByte(s, '<'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
