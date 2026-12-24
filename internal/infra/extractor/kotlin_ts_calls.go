//go:build cgo

// Package extractor — kotlin_ts_calls.go: pass 2 of the Kotlin extractor, one call site per call_expression.
// Grammar notes and design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import (
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
)

func (r *ktRun) pass2(root *sitter.Node) { r.walkCalls(root) }

func (r *ktRun) walkCalls(n *sitter.Node) {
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

func (r *ktRun) handleCall(n *sitter.Node) {
	if n.NamedChildCount() == 0 {
		return
	}
	caller, class := r.ktEnclosing(n)
	if caller == "" {
		return
	}
	site, ok := r.callSite(n)
	if !ok {
		return
	}
	site.Caller, site.Class = caller, class
	r.facts.Calls = append(r.facts.Calls, site)
}

func (r *ktRun) callSite(call *sitter.Node) (ktCallSite, bool) {
	first := call.NamedChild(0)
	switch first.Type() {
	case "simple_identifier":
		name := first.Content(r.source)
		return ktCallSite{Kind: ktRecvNone, Method: name, Written: name}, true
	case "navigation_expression":
		return r.memberCallSite(call, first)
	}
	return ktCallSite{}, false
}

func (r *ktRun) memberCallSite(call, nav *sitter.Node) (ktCallSite, bool) {
	if nav.NamedChildCount() < 2 {
		return ktCallSite{}, false
	}
	obj, suffix := nav.NamedChild(0), nav.NamedChild(1)
	if suffix.Type() != "navigation_suffix" {
		return ktCallSite{}, false
	}
	m := ktFirstNamedChildOfType(suffix, "simple_identifier")
	if m == nil {
		return ktCallSite{}, false
	}
	method := m.Content(r.source)
	objText := strings.TrimSpace(obj.Content(r.source))
	site := ktCallSite{Kind: ktRecvOpaque, Recv: objText, Method: method, Written: objText + "." + method}

	switch obj.Type() {
	case "simple_identifier":
		typ, found := r.lookupVar(call, objText)
		r.setReceiver(&site, typ, found)
	case "this_expression":
		site.Kind = ktRecvThis
	case "navigation_expression":
		if prop := r.thisProperty(obj); prop != "" {
			if typ, found := r.lookupClassProp(call, prop); found {
				r.setReceiver(&site, typ, true)
			}
		}
	case "call_expression":
		if t := r.constructorType(obj); t != "" {
			site.Kind, site.RecvType = ktRecvTyped, t
		}
	}
	return site, true
}

// setReceiver classifies a receiver from what a scope lookup found.
func (r *ktRun) setReceiver(site *ktCallSite, typ string, found bool) {
	switch {
	case !found:
		site.Kind = ktRecvFree
	case typ == "":
		site.Kind = ktRecvUnknown
	default:
		site.Kind, site.RecvType = ktRecvTyped, typ
	}
}

// thisProperty returns p for the receiver `this.p`, "" for any other shape.
func (r *ktRun) thisProperty(nav *sitter.Node) string {
	if nav.NamedChildCount() < 2 || nav.NamedChild(0).Type() != "this_expression" {
		return ""
	}
	suffix := nav.NamedChild(1)
	if suffix.Type() != "navigation_suffix" {
		return ""
	}
	if id := ktFirstNamedChildOfType(suffix, "simple_identifier"); id != nil {
		return id.Content(r.source)
	}
	return ""
}

// constructorType returns T for a call that looks like a constructor call
// T(...): a plain, upper-case callee.
func (r *ktRun) constructorType(call *sitter.Node) string {
	if call.NamedChildCount() == 0 {
		return ""
	}
	first := call.NamedChild(0)
	if first.Type() != "simple_identifier" {
		return ""
	}
	if name := first.Content(r.source); ktIsUpper(name) {
		return name
	}
	return ""
}

// ktEnclosing names the nearest function around n and the class declaring it;
// code outside any function has no caller entity.
func (r *ktRun) ktEnclosing(n *sitter.Node) (fn, class string) {
	for cur := n.Parent(); cur != nil; cur = cur.Parent() {
		if cur.Type() != "function_declaration" {
			continue
		}
		nameNode := ktFuncName(cur)
		if nameNode == nil {
			return "", ""
		}
		name := nameNode.Content(r.source)
		if cls := r.ktEnclosingClassFQN(cur); cls != "" {
			return cls + "." + name, cls
		}
		return r.mod + "." + name, ""
	}
	return "", ""
}

// ktEnclosingClassFQN walks upward from a function_declaration to find the
// nearest class_declaration or object_declaration via class_body.
func (r *ktRun) ktEnclosingClassFQN(fn *sitter.Node) string {
	for cur := fn.Parent(); cur != nil; cur = cur.Parent() {
		if cur.Type() != "class_body" {
			continue
		}
		parent := cur.Parent()
		if parent == nil {
			return ""
		}
		switch parent.Type() {
		case "class_declaration", "object_declaration":
			if ti := ktFirstNamedChildOfType(parent, "type_identifier"); ti != nil {
				return r.mod + "." + ti.Content(r.source)
			}
		}
		return ""
	}
	return ""
}
