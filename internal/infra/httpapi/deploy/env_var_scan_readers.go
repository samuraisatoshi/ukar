package deployhttp

// env_var_scan_readers.go — CD-ENVSCAN-HELPER-INDIRECTION. Dedicated env-read
// scanner for deploy.manifest-env-var-scan, replacing the coarse line-keyword
// reuse of migrate-scan (SRP). Three fixes over the old behaviour (real
// false-negative reported by acme-api — classification-worker-go reached a
// runtime fail-open):
//   1. Go files are parsed as AST and helper indirection is resolved ONE
//      level: a function whose body calls os.Getenv/os.LookupEnv on one of
//      its own string params is an "env reader"; call sites passing a string
//      literal to that param count as reads of that env var.
//   2. reads_found and dynamic_reads are reported so "no reads seen" is
//      never conflated with "all reads declared" (the old undeclared:[]
//      silent false-green).
//   3. Non-literal keys (os.Getenv(expr), process.env[expr]) count as
//      dynamic_reads — explicit "unanalysable", never ignored.
//
// Scope: one indirection level, matched by function NAME (package-agnostic —
// a same-name reader in another package would alias; acceptable for a
// heuristic scanner whose false direction is now WARN, not silent green).
// _test.go files are skipped: test-only reads are not deploy config.

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// envScanResult aggregates literal env reads, unanalysable reads and the
// detected Go env-reader helpers across a source tree.
type envScanResult struct {
	Keys         []string
	ReadsFound   int
	DynamicReads int
	Readers      []string
}

// scanEnvReads walks root and collects env var reads from .go (AST, helper
// indirection) and .ts/.py/.sh (line patterns) files.
func scanEnvReads(root string) (envScanResult, error) {
	var goFiles, textFiles []string
	textExts := map[string]bool{".ts": true, ".py": true, ".sh": true, ".bash": true}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped, never fatal
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasSuffix(path, "_test.go"):
		case filepath.Ext(path) == ".go":
			goFiles = append(goFiles, path)
		case textExts[filepath.Ext(path)]:
			textFiles = append(textFiles, path)
		}
		return nil
	})
	if err != nil {
		return envScanResult{}, fmt.Errorf("env-var-scan: walk %q: %w", root, err)
	}

	res := envScanResult{}
	keySet := map[string]bool{}

	// Pass 1 — parse every Go file once and detect env-reader helpers.
	fset := token.NewFileSet()
	asts := make([]*ast.File, 0, len(goFiles))
	for _, p := range goFiles {
		f, perr := parser.ParseFile(fset, p, nil, 0)
		if perr != nil {
			continue // unparsable file: line fallback below
		}
		asts = append(asts, f)
	}
	readers := map[string]int{} // helper name → index of the key param
	type posRange struct{ start, end token.Pos }
	var readerBodies []posRange // os.Getenv(param) inside these is the mechanism, not a usage
	for _, f := range asts {
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			if idx, ok := envReaderParamIndex(fd); ok {
				readers[fd.Name.Name] = idx
				readerBodies = append(readerBodies, posRange{fd.Body.Pos(), fd.Body.End()})
			}
		}
	}
	insideReader := func(pos token.Pos) bool {
		for _, r := range readerBodies {
			if pos >= r.start && pos <= r.end {
				return true
			}
		}
		return false
	}

	// Pass 2 — count reads: direct os.Getenv/LookupEnv + reader call sites.
	for _, f := range asts {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if isOSEnvCall(call) {
				if key, ok := literalArg(call, 0); ok {
					res.ReadsFound++
					keySet[key] = true
				} else if !insideReader(call.Pos()) {
					res.DynamicReads++
				}
				return true
			}
			if name, ok := calleeName(call); ok {
				if idx, isReader := readers[name]; isReader {
					if key, ok := literalArg(call, idx); ok {
						res.ReadsFound++
						keySet[key] = true
					} else {
						res.DynamicReads++
					}
				}
			}
			return true
		})
	}

	// Text files — line patterns (TS/PY/SH) with explicit dynamic detection.
	for _, p := range textFiles {
		scanTextEnvReads(p, keySet, &res)
	}

	for k := range keySet {
		res.Keys = append(res.Keys, k)
	}
	sort.Strings(res.Keys)
	for name := range readers {
		res.Readers = append(res.Readers, name)
	}
	sort.Strings(res.Readers)
	return res, nil
}

// envReaderParamIndex reports whether fd is an env-reader helper: its body
// calls os.Getenv/os.LookupEnv passing one of fd's own params, whose index is
// returned.
func envReaderParamIndex(fd *ast.FuncDecl) (int, bool) {
	if fd.Type.Params == nil {
		return 0, false
	}
	paramIdx := map[string]int{}
	i := 0
	for _, field := range fd.Type.Params.List {
		for _, n := range field.Names {
			paramIdx[n.Name] = i
			i++
		}
	}
	found, idx := false, 0
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isOSEnvCall(call) || len(call.Args) == 0 {
			return true
		}
		if id, ok := call.Args[0].(*ast.Ident); ok {
			if pi, isParam := paramIdx[id.Name]; isParam {
				found, idx = true, pi
				return false
			}
		}
		return true
	})
	return idx, found
}

// isOSEnvCall reports whether call is os.Getenv(...) or os.LookupEnv(...).
func isOSEnvCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "os" {
		return false
	}
	return sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv"
}

// calleeName resolves the called function's bare name (plain Ident or the
// last selector segment — method / pkg-qualified calls match by name).
func calleeName(call *ast.CallExpr) (string, bool) {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name, true
	case *ast.SelectorExpr:
		return fn.Sel.Name, true
	}
	return "", false
}

// literalArg extracts a string literal argument at index i.
func literalArg(call *ast.CallExpr, i int) (string, bool) {
	if i >= len(call.Args) {
		return "", false
	}
	lit, ok := call.Args[i].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil || s == "" {
		return "", false
	}
	return s, true
}

// scanTextEnvReads line-scans TS/PY/SH sources. Literal keys are collected;
// bracket access with a non-literal expression counts as a dynamic read.
func scanTextEnvReads(path string, keySet map[string]bool, res *envScanResult) {
	f, err := os.Open(path) //nolint:gosec // path comes from WalkDir
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		for _, m := range []struct{ prefix, closer string }{
			{"process.env.", ""},
			{"process.env[", "]"},
			{"os.environ[", "]"},
			{"os.environ.get(", ")"},
		} {
			rest := line
			for {
				idx := strings.Index(rest, m.prefix)
				if idx < 0 {
					break
				}
				rest = rest[idx+len(m.prefix):]
				if m.closer == "" { // dotted access: read identifier
					key := leadingIdent(rest)
					if key != "" {
						res.ReadsFound++
						keySet[key] = true
					}
					continue
				}
				end := strings.Index(rest, m.closer)
				if end < 0 {
					break
				}
				expr := strings.TrimSpace(rest[:end])
				if key, ok := unquoteJS(expr); ok {
					res.ReadsFound++
					keySet[key] = true
				} else if expr != "" {
					res.DynamicReads++
				}
				rest = rest[end:]
			}
		}
	}
}

// leadingIdent returns the leading [A-Za-z0-9_]+ run of s.
func leadingIdent(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return s[:i]
	}
	return s
}

// unquoteJS unquotes a single- or double-quoted JS/PY string literal.
func unquoteJS(s string) (string, bool) {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		inner := s[1 : len(s)-1]
		if inner != "" && !strings.ContainsAny(inner, `'"`) {
			return inner, true
		}
	}
	return "", false
}
