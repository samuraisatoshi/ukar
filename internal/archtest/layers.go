// Package archtest checks the layer rules of a bounded context by reading the imports
// of its Go files. It guards the hexagonal design: see the vault note
// obsidian-vault/14-Domain-Design/doc-summarize-design.md.
package archtest

import (
	"bufio"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// MaxFileLines is the longest source file that the rules allow.
const MaxFileLines = 540

// Rule limits one folder (and its sub-folders).
type Rule struct {
	// Name is the rule id used for a third-party import: R1 domain, R2 application, R6 adapter.
	Name string
	// Dir is the folder, relative to the root.
	Dir string
	// AllowedInternal lists the module import paths (and their sub-paths) that the folder may import.
	AllowedInternal []string
	// AllowThirdParty lets the folder import packages outside the module and the standard library.
	AllowThirdParty bool
}

// Violation is one broken rule at one place.
type Violation struct {
	Rule   string
	File   string
	Line   int
	Detail string
	// Import is the imported path of an import violation, or "" for a file rule such as R5.
	Import string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s %s:%d %s", v.Rule, v.File, v.Line, v.Detail)
}

// DocSummaryRules are the layer rules of the docsummary context.
//
//	R1 the domain imports only the standard library.
//	R2 the application imports only the standard library and the docsummary domain.
//	R3 the domain, the application and an adapter do not import infrastructure.
//	R4 they do not import another context.
//	R5 no file has more than MaxFileLines lines.
//	R6 an adapter imports only the standard library, the docsummary domain and the ste, inference and filemanager domains.
//	R7 the HTTP adapter imports only the standard library, the docsummary domain, the docsummary application and httputil.
func DocSummaryRules(module string) []Rule {
	return []Rule{
		{Name: "R1", Dir: "internal/domain/docsummary"},
		{Name: "R2", Dir: "internal/app/docsummary", AllowedInternal: []string{module + "/internal/domain/docsummary"}},
		{Name: "R6", Dir: "internal/infra/docsummary", AllowedInternal: []string{
			module + "/internal/domain/docsummary", module + "/internal/domain/ste", module + "/internal/domain/inference",
			module + "/internal/domain/filemanager",
		}},
		{Name: "R7", Dir: "internal/infra/httpapi/docsummary", AllowedInternal: []string{
			module + "/internal/domain/docsummary", module + "/internal/app/docsummary", module + "/internal/infra/httputil",
		}},
	}
}

// ModulePath reads the module path from the go.mod file in root.
func ModulePath(root string) (string, error) {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("archtest: read go.mod in %s: %w", root, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "module "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", fmt.Errorf("archtest: no module line in go.mod of %s", root)
}

// CheckLayers applies the rules to the files under root and returns every violation,
// sorted by file and line. A folder that does not exist has no violation.
func CheckLayers(root string, rules []Rule) ([]Violation, error) {
	module, err := ModulePath(root)
	if err != nil {
		return nil, err
	}
	var out []Violation
	for _, r := range rules {
		vs, err := checkDir(root, module, r)
		if err != nil {
			return nil, err
		}
		out = append(out, vs...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

func checkDir(root, module string, r Rule) ([]Violation, error) {
	base := filepath.Join(root, filepath.FromSlash(r.Dir))
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil, nil
	}
	var out []Violation
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		vs, err := checkFile(path, rel, module, r)
		out = append(out, vs...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("archtest: walk %s: %w", r.Dir, err)
	}
	return out, nil
}

func checkFile(path, rel, module string, r Rule) ([]Violation, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("archtest: read %s: %w", rel, err)
	}
	var out []Violation
	if n := strings.Count(string(raw), "\n"); n > MaxFileLines {
		out = append(out, Violation{Rule: "R5", File: rel, Line: n, Detail: fmt.Sprintf("file has %d lines, the limit is %d", n, MaxFileLines)})
	}
	if strings.HasSuffix(rel, "_test.go") {
		return out, nil // tests may import test helpers; the layer rules cover production code
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, raw, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("archtest: parse %s: %w", rel, err)
	}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("archtest: import path %s in %s: %w", imp.Path.Value, rel, err)
		}
		if rule, detail := classify(p, module, r); rule != "" {
			out = append(out, Violation{Rule: rule, File: rel, Line: fset.Position(imp.Pos()).Line, Import: p, Detail: detail})
		}
	}
	return out, nil
}

// classify returns the broken rule and a detail for one import, or an empty rule when it is allowed.
func classify(p, module string, r Rule) (rule, detail string) {
	switch {
	case inModule(p, module):
		switch {
		case allowedInternal(p, r.AllowedInternal): // an explicit allowance wins, so an adapter may name one helper package
			return "", ""
		case hasPathPrefix(p, module+"/internal/infra"):
			return "R3", "imports infrastructure: " + p
		default:
			return "R4", "imports another context: " + p
		}
	case isStd(p), r.AllowThirdParty:
		return "", ""
	default:
		return r.Name, "imports a third-party package: " + p
	}
}

func inModule(p, module string) bool { return hasPathPrefix(p, module) }

func hasPathPrefix(p, prefix string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }

func allowedInternal(p string, allowed []string) bool {
	for _, a := range allowed {
		if hasPathPrefix(p, a) {
			return true
		}
	}
	return false
}

// isStd reports a standard library path: its first element has no dot.
func isStd(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return !strings.Contains(first, ".")
}
