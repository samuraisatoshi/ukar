//go:build cgo

// Package extractor — kotlin_ts_scope.go: declared type of a name near a call, explicit types only.
// Design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import (
	sitter "github.com/smacker/go-tree-sitter"
)

// lookupVar finds name among the declarations visible at from, innermost scope first;
// a found name with an unreadable type still hides outer names.
func (r *ktRun) lookupVar(from *sitter.Node, name string) (typ string, found bool) {
	insideFn := false
	child := from
	for cur := from.Parent(); cur != nil; child, cur = cur, cur.Parent() {
		switch cur.Type() {
		case "statements":
			if t, ok := r.localBefore(cur, child, name); ok {
				return t, true
			}
		case "function_declaration":
			insideFn = true
			if t, ok := r.paramOf(cur, name); ok {
				return t, true
			}
		case "class_body":
			if t, ok := r.memberProperty(cur, name); ok {
				return t, true
			}
		case "class_declaration", "object_declaration":
			if t, ok := r.ctorParam(cur, name, insideFn); ok {
				return t, true
			}
		}
	}
	return "", false
}

// lookupClassProp finds a property of the class that surrounds from, for the
// receiver this.name: members and constructor properties only.
func (r *ktRun) lookupClassProp(from *sitter.Node, name string) (typ string, found bool) {
	for cur := from.Parent(); cur != nil; cur = cur.Parent() {
		if cur.Type() != "class_declaration" && cur.Type() != "object_declaration" {
			continue
		}
		if body := ktFirstNamedChildOfType(cur, "class_body"); body != nil {
			if t, ok := r.memberProperty(body, name); ok {
				return t, true
			}
		}
		return r.ctorParam(cur, name, true)
	}
	return "", false
}

// localBefore looks for a local declared before the statement that holds the call.
func (r *ktRun) localBefore(stmts, upto *sitter.Node, name string) (string, bool) {
	for i := 0; i < int(stmts.NamedChildCount()); i++ {
		c := stmts.NamedChild(i)
		if ktSameNode(c, upto) {
			break
		}
		if c.Type() != "property_declaration" {
			continue
		}
		if n, t := r.propertyDecl(c); n == name {
			return t, true
		}
	}
	return "", false
}

func (r *ktRun) paramOf(fn *sitter.Node, name string) (string, bool) {
	params := ktFirstNamedChildOfType(fn, "function_value_parameters")
	if params == nil {
		return "", false
	}
	for i := 0; i < int(params.NamedChildCount()); i++ {
		p := params.NamedChild(i)
		if p.Type() != "parameter" {
			continue
		}
		if id := ktFirstNamedChildOfType(p, "simple_identifier"); id != nil && id.Content(r.source) == name {
			return r.declaredType(p), true
		}
	}
	return "", false
}

func (r *ktRun) memberProperty(body *sitter.Node, name string) (string, bool) {
	for i := 0; i < int(body.NamedChildCount()); i++ {
		c := body.NamedChild(i)
		if c.Type() != "property_declaration" {
			continue
		}
		if n, t := r.propertyDecl(c); n == name {
			return t, true
		}
	}
	return "", false
}

// ctorParam finds a primary-constructor parameter. Only val/var parameters are
// properties; a plain parameter is visible outside functions only.
func (r *ktRun) ctorParam(cls *sitter.Node, name string, insideFn bool) (string, bool) {
	ctor := ktFirstNamedChildOfType(cls, "primary_constructor")
	if ctor == nil {
		return "", false
	}
	for i := 0; i < int(ctor.NamedChildCount()); i++ {
		p := ctor.NamedChild(i)
		if p.Type() != "class_parameter" {
			continue
		}
		id := ktFirstNamedChildOfType(p, "simple_identifier")
		if id == nil || id.Content(r.source) != name {
			continue
		}
		if ktFirstNamedChildOfType(p, "binding_pattern_kind") != nil || !insideFn {
			return r.declaredType(p), true
		}
	}
	return "", false
}

// propertyDecl returns the declared name of a property_declaration and its
// type: explicit, or the constructor called by its initialiser.
func (r *ktRun) propertyDecl(p *sitter.Node) (name, typ string) {
	vd := ktFirstNamedChildOfType(p, "variable_declaration")
	if vd == nil {
		return "", ""
	}
	id := ktFirstNamedChildOfType(vd, "simple_identifier")
	if id == nil {
		return "", ""
	}
	name = id.Content(r.source)
	if typ = r.declaredType(vd); typ != "" {
		return name, typ
	}
	if init := ktFirstNamedChildOfType(p, "call_expression"); init != nil {
		typ = r.constructorType(init)
	}
	return name, typ
}

// declaredType returns the explicit type written on a parameter or variable declaration,
// "" when there is none or it is not a plain named type.
func (r *ktRun) declaredType(n *sitter.Node) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "user_type" || c.Type() == "nullable_type" {
			return ktTypeName(c, r.source)
		}
	}
	return ""
}

func ktSameNode(a, b *sitter.Node) bool {
	return a.StartByte() == b.StartByte() && a.EndByte() == b.EndByte() && a.Type() == b.Type()
}
