//go:build cgo

// Package extractor — java_ts_extractor.go
// JavaTSExtractor maps Java with the go-tree-sitter java grammar, for the cgo build (CD-DOMAINMAP-JAVA).
// It fills the shared javaFile model, and it is the only Java extractor that reads calls.
package extractor

import (
	"context"
	"fmt"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/java"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*JavaTSExtractor)(nil)

// JavaTSExtractor analyses Java source files with tree-sitter.
type JavaTSExtractor struct{}

// NewJavaTSExtractor returns a ready-to-use JavaTSExtractor.
func NewJavaTSExtractor() *JavaTSExtractor { return &JavaTSExtractor{} }

// Extract implements domainmap.Extractor.
func (e *JavaTSExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return javaExtract(ctx, opts, "java tree-sitter extractor", parseJavaTS, true)
}

func parseJavaTS(path string, src []byte) (javaFile, error) {
	root, err := sitter.ParseCtx(context.Background(), src, java.GetLanguage())
	if err != nil {
		return javaFile{}, fmt.Errorf("parse %s: %w", path, err)
	}
	p := &javaTSParser{src: src, f: javaFile{path: path}}
	for i := 0; i < int(root.NamedChildCount()); i++ {
		p.top(root.NamedChild(i))
	}
	return p.f, nil
}

type javaTSParser struct {
	src []byte
	f   javaFile
}

func (p *javaTSParser) text(n *sitter.Node) string { return n.Content(p.src) }

func row(n *sitter.Node) int    { return int(n.StartPoint().Row) + 1 }
func endRow(n *sitter.Node) int { return int(n.EndPoint().Row) + 1 }

func (p *javaTSParser) top(n *sitter.Node) {
	switch n.Type() {
	case "package_declaration":
		if n.NamedChildCount() > 0 {
			p.f.pkg, p.f.pkgLine = p.text(n.NamedChild(0)), row(n)
		}
	case "import_declaration":
		p.importDecl(n)
	default:
		p.typeDecl(n, "")
	}
}

func (p *javaTSParser) importDecl(n *sitter.Node) {
	name, wildcard := "", false
	for i := 0; i < int(n.NamedChildCount()); i++ {
		switch c := n.NamedChild(i); c.Type() {
		case "scoped_identifier", "identifier":
			name = p.text(c)
		case "asterisk":
			wildcard = true
		}
	}
	if name == "" {
		return
	}
	if wildcard {
		name += ".*"
	}
	p.f.imports = append(p.f.imports, name)
}

var javaTypeNodes = map[string]bool{
	"class_declaration": true, "interface_declaration": true, "enum_declaration": true, "record_declaration": true,
}

// typeDecl adds the type n and its nested types. outer is the name of the enclosing type, or "".
func (p *javaTSParser) typeDecl(n *sitter.Node, outer string) {
	if !javaTypeNodes[n.Type()] {
		return
	}
	nameNode := n.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	name := p.text(nameNode)
	if outer != "" {
		name = outer + "." + name
	}
	t := javaType{name: name, isInterface: n.Type() == "interface_declaration", line: row(nameNode), endLine: endRow(n)}
	if sc := n.ChildByFieldName("superclass"); sc != nil && sc.NamedChildCount() > 0 {
		t.extends = append(t.extends, p.text(sc.NamedChild(0)))
	}
	if si := n.ChildByFieldName("interfaces"); si != nil {
		t.implements = p.typeList(si)
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if c := n.NamedChild(i); c.Type() == "extends_interfaces" {
			t.extends = append(t.extends, p.typeList(c)...)
		}
	}
	idx := len(p.f.types)
	p.f.types = append(p.f.types, t)
	if body := n.ChildByFieldName("body"); body != nil {
		p.members(body, idx, name)
	}
}

// typeList gives the types of the type_list inside n, as written.
func (p *javaTSParser) typeList(n *sitter.Node) []string {
	var out []string
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if l := n.NamedChild(i); l.Type() == "type_list" {
			for j := 0; j < int(l.NamedChildCount()); j++ {
				out = append(out, p.text(l.NamedChild(j)))
			}
		}
	}
	return out
}

// members reads the methods, constructors and nested types of a type body. An enum keeps them in
// enum_body_declarations.
func (p *javaTSParser) members(body *sitter.Node, idx int, typeName string) {
	for i := 0; i < int(body.NamedChildCount()); i++ {
		c := body.NamedChild(i)
		switch c.Type() {
		case "method_declaration", "constructor_declaration":
			p.method(c, idx)
		case "enum_body_declarations":
			p.members(c, idx, typeName)
		default:
			p.typeDecl(c, typeName)
		}
	}
}

func (p *javaTSParser) method(n *sitter.Node, idx int) {
	nameNode := n.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	m := javaMethod{name: p.text(nameNode), line: row(nameNode), endLine: endRow(n)}
	if body := n.ChildByFieldName("body"); body != nil {
		m.calls = p.calls(body, nil)
	}
	p.f.types[idx].methods = append(p.f.types[idx].methods, m)
}

// calls collects the method invocations under n. A receiver that is not this or a name is kept as "?",
// and javaCallee drops it.
func (p *javaTSParser) calls(n *sitter.Node, out []javaCall) []javaCall {
	if n.Type() == "method_invocation" {
		if name := n.ChildByFieldName("name"); name != nil {
			recv := ""
			if obj := n.ChildByFieldName("object"); obj != nil {
				switch obj.Type() {
				case "this", "identifier":
					recv = p.text(obj)
				default:
					recv = "?"
				}
			}
			out = append(out, javaCall{receiver: recv, name: p.text(name)})
		}
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		out = p.calls(n.NamedChild(i), out)
	}
	return out
}
