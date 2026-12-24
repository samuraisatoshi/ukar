// Package gosections is the SectionExtractor adapter for Go source: one section per top-level item.
// It imports the docsummary domain and the standard library only.
package gosections

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// Extractor lists the package clause and the top-level declarations of Go source.
type Extractor struct{}

var _ docsummary.SectionExtractor = Extractor{}

// Supports is true for Go source only.
func (Extractor) Supports(kind docsummary.SourceKind) bool { return kind == docsummary.KindGo }

// Extract returns the sections in source order. A text that does not parse is an error.
func (Extractor) Extract(text string) ([]docsummary.Section, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "source.go", text, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("gosections: parse Go source: %w", err)
	}
	sections := make([]docsummary.Section, 0, len(file.Decls)+1)
	pkg, err := newSection(fset, "package "+file.Name.Name, file.Package, file.Package)
	if err != nil {
		return nil, err
	}
	sections = append(sections, pkg)
	for _, decl := range file.Decls {
		title, err := titleOf(decl)
		if err != nil {
			return nil, err
		}
		if title == "" {
			continue
		}
		// The start is the keyword, never the doc comment. End is one past the last character.
		sec, err := newSection(fset, title, decl.Pos(), decl.End()-1)
		if err != nil {
			return nil, err
		}
		sections = append(sections, sec)
	}
	return sections, nil
}

// newSection reads the lines without //line directives, so a range always points at the real file.
func newSection(fset *token.FileSet, title string, from, to token.Pos) (docsummary.Section, error) {
	rng, err := docsummary.NewRange(fset.PositionFor(from, false).Line, fset.PositionFor(to, false).Line)
	if err != nil {
		return docsummary.Section{}, fmt.Errorf("gosections: range of %q: %w", title, err)
	}
	sec, err := docsummary.NewSection(title, rng)
	if err != nil {
		return docsummary.Section{}, fmt.Errorf("gosections: section %q: %w", title, err)
	}
	return sec, nil
}

// titleOf returns the title of a declaration, or an empty title when it has no section (an import).
func titleOf(decl ast.Decl) (string, error) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		return funcTitle(d)
	case *ast.GenDecl:
		return genTitle(d), nil
	}
	return "", fmt.Errorf("gosections: unsupported declaration %T", decl)
}

func funcTitle(d *ast.FuncDecl) (string, error) {
	if d.Recv == nil {
		return "func " + d.Name.Name, nil
	}
	if len(d.Recv.List) != 1 {
		return "", fmt.Errorf("gosections: method %s has %d receivers, want 1", d.Name.Name, len(d.Recv.List))
	}
	recv, err := recvName(d.Recv.List[0].Type)
	if err != nil {
		return "", fmt.Errorf("gosections: method %s: %w", d.Name.Name, err)
	}
	return "func (" + recv + ") " + d.Name.Name, nil
}

// recvName shows *Type for a pointer receiver and drops the type arguments of a generic receiver.
func recvName(expr ast.Expr) (string, error) {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name, nil
	case *ast.StarExpr:
		inner, err := recvName(t.X)
		if err != nil {
			return "", err
		}
		return "*" + inner, nil
	case *ast.ParenExpr:
		return recvName(t.X)
	case *ast.IndexExpr:
		return recvName(t.X)
	case *ast.IndexListExpr:
		return recvName(t.X)
	}
	return "", fmt.Errorf("unsupported receiver type %T", expr)
}

// genTitle names a type, const or var declaration. A group has one title with all its names.
func genTitle(d *ast.GenDecl) string {
	if d.Tok == token.IMPORT {
		return ""
	}
	names := specNames(d.Specs)
	if d.Lparen.IsValid() {
		return listTitle(d.Tok.String()+" (", names, ")")
	}
	return listTitle(d.Tok.String()+" ", names, "")
}

func specNames(specs []ast.Spec) []string {
	var names []string
	for _, spec := range specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			names = append(names, s.Name.Name)
		case *ast.ValueSpec:
			for _, n := range s.Names {
				names = append(names, n.Name)
			}
		}
	}
	return names
}

const (
	nameSep  = ", "
	nameMore = ", ..."
)

// listTitle joins the names. Names that do not fit in MaxTitleRunes become ", ...".
func listTitle(open string, names []string, closing string) string {
	full := open + strings.Join(names, nameSep) + closing
	if runeLen(full) <= docsummary.MaxTitleRunes {
		return full
	}
	kept := 1
	used := runeLen(open+nameMore+closing) + runeLen(names[0])
	for ; kept < len(names); kept++ {
		cost := runeLen(nameSep) + runeLen(names[kept])
		if used+cost > docsummary.MaxTitleRunes {
			break
		}
		used += cost
	}
	return open + strings.Join(names[:kept], nameSep) + nameMore + closing
}

func runeLen(s string) int { return len([]rune(s)) }
