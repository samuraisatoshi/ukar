package stesweep

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// skippedDirs are not core error texts: dependencies, fixtures, build output and the installer localization.
var skippedDirs = map[string]bool{
	"vendor": true, "node_modules": true, "testdata": true, ".git": true, ".ukar": true, "dist": true, "spa": true,
	"i18n": true,
}

// protectedSubstrings are matched by code that reads error texts (strings.Contains on err.Error()).
// A rewrite keeps each of them in some error text, or the match breaks.
var protectedSubstrings = []string{
	"blocked", "not found", "ambiguous", "is required", "unknown source", "invalid terraform state JSON",
	"invalid CAI NDJSON", "no workspace mapped", "YAML_ANCHOR_LIMIT_EXCEEDED",
}

type finding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Text     string `json:"text"`
	Reason   string `json:"reason"`
	Words    int    `json:"words"`
	Sentence string `json:"sentence"`
}

// literalOf returns the text of a string literal or of a concatenation. A part that is not a literal becomes %v.
func literalOf(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, lok := literalOf(x.X)
		r, rok := literalOf(x.Y)
		if !lok && !rok {
			return "", false
		}
		if !lok {
			l = "%v"
		}
		if !rok {
			r = "%v"
		}
		return l + r, true
	case *ast.ParenExpr:
		return literalOf(x.X)
	}
	return "", false
}

// errorText returns the message literal of a call that builds a core error text, or false.
func errorText(call *ast.CallExpr) (string, token.Pos, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", 0, false
	}
	pkg, _ := sel.X.(*ast.Ident)
	var arg ast.Expr
	switch {
	case pkg != nil && pkg.Name == "fmt" && sel.Sel.Name == "Errorf" && len(call.Args) >= 1:
		arg = call.Args[0]
	case pkg != nil && pkg.Name == "errors" && sel.Sel.Name == "New" && len(call.Args) == 1:
		arg = call.Args[0]
	case sel.Sel.Name == "WriteError" && len(call.Args) >= 3:
		arg = call.Args[2]
	default:
		return "", 0, false
	}
	s, ok := literalOf(arg)
	return s, arg.Pos(), ok
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("root: %v", err)
	}
	return root
}

// scan lints every core error text of internal/ and cmd/ and returns the findings and all texts.
func scan(t *testing.T) ([]finding, []string) {
	t.Helper()
	root := repoRoot(t)
	var findings []finding
	var texts []string
	fset := token.NewFileSet()
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if skippedDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return fmt.Errorf("parse %s: %w", path, perr)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				text, pos, ok := errorText(call)
				if !ok {
					return true
				}
				texts = append(texts, text)
				rep := ste.Lint(text)
				for _, v := range rep.Violations {
					s := rep.Sentences[v.Index]
					rel, _ := filepath.Rel(root, path)
					findings = append(findings, finding{File: rel, Line: fset.Position(pos).Line, Text: text, Reason: v.Reason, Words: s.Words, Sentence: s.Text})
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", top, err)
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return findings, texts
}

// TestCoreErrorTextsFollowSTE fails on a core error text with Portuguese or a sentence over its limit.
// Report of all findings: STE_GO_REPORT=/path/report.json go test ./internal/stesweep/
func TestCoreErrorTextsFollowSTE(t *testing.T) {
	findings, texts := scan(t)
	if len(texts) < 500 {
		t.Fatalf("the scan found only %d error texts; the walk is wrong", len(texts))
	}
	if p := os.Getenv("STE_GO_REPORT"); p != "" {
		raw, _ := json.MarshalIndent(map[string]any{"texts": len(texts), "findings": findings}, "", "  ")
		_ = os.WriteFile(p, raw, 0o644)
	}
	for _, f := range findings {
		t.Errorf("%s:%d [%s, %d words] %s", f.File, f.Line, f.Reason, f.Words, truncate(f.Sentence, 110))
	}
}

// TestProtectedSubstringsStay checks that each text that code matches by substring still exists in some error text.
func TestProtectedSubstringsStay(t *testing.T) {
	_, texts := scan(t)
	all := strings.Join(texts, "\n")
	for _, sub := range protectedSubstrings {
		if !strings.Contains(all, sub) {
			t.Errorf("no error text holds %q, but code matches it", sub)
		}
	}
}

func truncate(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "..."
}
