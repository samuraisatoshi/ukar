//go:build cgo

// Package extractor — ts_ts_extractor_bindings.go
// Object-literal / arrow-const binding resolution for TSTSFileExtractor
// (CD-DOMAINMAP-TS-VUE): closes the gap where module-API shapes like
// `const tenantApi = { create() {} }` or `const bootstrap = () => {}` were
// invisible to the domain map. Split out of ts_ts_extractor.go to keep that
// file under the 550-LOC guardrail.
package extractor

import (
	sitter "github.com/smacker/go-tree-sitter"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// handleVarDecl extracts top-level function-valued bindings that function_declaration
// misses: arrow/function-expression consts (`const foo = () => {}`) as Func entities,
// and object literals with method properties (`const api = { create() {} }`, the common
// module-API shape in Vue/frontend code) as a Struct + Method entities. Object methods
// get a References→parent edge so the whole API surface survives finalize's prune of
// isolated nodes.
func (r *tsRun) handleVarDecl(n *sitter.Node) {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		d := n.NamedChild(i)
		if d.Type() != "variable_declarator" {
			continue
		}
		name := d.ChildByFieldName("name")
		value := d.ChildByFieldName("value")
		if name == nil || value == nil || name.Type() != "identifier" {
			continue
		}
		declName := name.Content(r.source)
		switch value.Type() {
		case "arrow_function", "function", "function_expression":
			line := int(d.StartPoint().Row) + 1
			endLine := int(d.EndPoint().Row) + 1
			r.addEntity(r.mod+"."+declName, domainmap.EntityKindFunc, declName, r.mod, r.path, line, endLine)
		case "object":
			r.handleObjectLiteral(declName, value)
		}
	}
}

// handleObjectLiteral emits a Struct entity for an object-literal binding and a Method
// entity (+ References→object) for each function-valued property, so calls like
// `tenantApi.create()` resolve to a real entity instead of vanishing. Only emits the
// object when it has at least one method property (pure-data objects are not mapped).
func (r *tsRun) handleObjectLiteral(objName string, obj *sitter.Node) {
	objFQN := r.mod + "." + objName
	emittedParent := false
	for i := 0; i < int(obj.NamedChildCount()); i++ {
		p := obj.NamedChild(i)
		var methodName string
		switch p.Type() {
		case "method_definition":
			if nm := p.ChildByFieldName("name"); nm != nil {
				methodName = nm.Content(r.source)
			}
		case "pair":
			key := p.ChildByFieldName("key")
			val := p.ChildByFieldName("value")
			if key != nil && val != nil {
				switch val.Type() {
				case "arrow_function", "function", "function_expression":
					methodName = key.Content(r.source)
				}
			}
		}
		if methodName == "" {
			continue
		}
		if !emittedParent {
			r.addEntity(objFQN, domainmap.EntityKindStruct, objName, r.mod, r.path, int(obj.StartPoint().Row)+1, int(obj.EndPoint().Row)+1)
			emittedParent = true
		}
		mFQN := objFQN + "." + methodName
		r.addEntity(mFQN, domainmap.EntityKindMethod, methodName, r.mod, r.path, int(p.StartPoint().Row)+1, int(p.EndPoint().Row)+1)
		r.addRel(mFQN, objFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
	}
}

// bindingFQN resolves the FQN of an anonymous function/arrow/method node from its
// binding context: the value of a variable_declarator (mod.name), or a property inside
// an object literal bound to a declarator (mod.obj.prop). Returns "" when unresolvable.
func (r *tsRun) bindingFQN(fn *sitter.Node) string {
	if p := fn.Parent(); p != nil && p.Type() == "variable_declarator" {
		if nm := p.ChildByFieldName("name"); nm != nil {
			return r.mod + "." + nm.Content(r.source)
		}
	}
	prop := fn
	if p := fn.Parent(); p != nil && p.Type() == "pair" {
		prop = p
	}
	var propName string
	switch prop.Type() {
	case "pair":
		if k := prop.ChildByFieldName("key"); k != nil {
			propName = k.Content(r.source)
		}
	case "method_definition":
		if k := prop.ChildByFieldName("name"); k != nil {
			propName = k.Content(r.source)
		}
	}
	if propName == "" {
		return ""
	}
	obj := prop.Parent()
	if obj == nil || obj.Type() != "object" {
		return ""
	}
	decl := obj.Parent()
	if decl == nil || decl.Type() != "variable_declarator" {
		return ""
	}
	if nm := decl.ChildByFieldName("name"); nm != nil {
		return r.mod + "." + nm.Content(r.source) + "." + propName
	}
	return ""
}
