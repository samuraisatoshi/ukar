package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// forbiddenModelRE blocks hardcoded vendor/model IDs inside production Go string literals.
// Providers and models must come from config/ai-providers.yaml or environment overrides.
var forbiddenModelRE = regexp.MustCompile(`(?i)(llama3|granite[0-9]|gemma[0-9]|gpt-oss|qwen[0-9]|claude-haiku|claude-sonnet|claude-opus)`)

func isAllowedModelPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	switch {
	case rel == "internal/domain/tokenmetrics/entity.go":
		// Pricing table keys map reported model names to cost per million tokens.
		return true
	case rel == "internal/infra/httpapi/agents/ops_extended.go":
		// Explicit allowlist for external agent catalog API.
		return true
	case strings.HasPrefix(rel, "internal/installer/"):
		// Installer advisory strings and setup instructions.
		return true
	default:
		return false
	}
}

func TestNoHardcodedAIModelsInProduction(t *testing.T) {
	roots := []string{
		filepath.Join("..", "..", "cmd"),
		filepath.Join("..", "..", "internal"),
	}
	repoRoot := filepath.Join("..", "..")
	fset := token.NewFileSet()
	var violations []string

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			if isAllowedModelPath(rel) {
				return nil
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				return perr
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, uerr := strconv.Unquote(lit.Value)
				if uerr != nil {
					val = lit.Value
				}
				if forbiddenModelRE.MatchString(val) {
					pos := fset.Position(lit.Pos())
					violations = append(violations, rel+":"+strconv.Itoa(pos.Line)+": "+lit.Value)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("hardcoded AI model literals found in production Go code (move to config/ai-providers.yaml):\n%s", strings.Join(violations, "\n"))
	}
}
