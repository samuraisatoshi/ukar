package archtest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const module = "github.com/samuraisatoshi/ukar"

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "go.mod", "module "+module+"\n\ngo 1.22\n")
	return root
}

func src(imports ...string) string {
	var b strings.Builder
	b.WriteString("package docsummary\n\nimport (\n")
	for _, i := range imports {
		b.WriteString("\t\"" + i + "\"\n")
	}
	b.WriteString(")\n")
	return b.String()
}

func rulesOf(vs []Violation) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Rule
	}
	return out
}

func TestCheckLayers_CleanTreeAndMissingFolders(t *testing.T) {
	root := tree(t)
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 0 {
		t.Fatalf("missing folders must be fine: %v %v", got, err)
	}
	write(t, root, "internal/domain/docsummary/a.go", src("fmt", "go/parser", "strings"))
	write(t, root, "internal/app/docsummary/b.go", src("context", module+"/internal/domain/docsummary"))
	write(t, root, "internal/app/docsummary/sub/c.go", src("errors", module+"/internal/domain/docsummary"))
	got, err = CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 0 {
		t.Fatalf("clean tree: want no violation, got %v %v", got, err)
	}
}

// One deliberate violation per rule: exactly these five must be reported, in file order.
func TestCheckLayers_FiveDeliberateViolations(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/app/docsummary/c.go", src(module+"/internal/domain/ste"))                                  // R4 another context
	write(t, root, "internal/app/docsummary/d.go", src(module+"/internal/infra/fsconfine"))                             // R3 infrastructure
	write(t, root, "internal/domain/docsummary/a.go", src("github.com/x/y"))                                            // R1 third party
	write(t, root, "internal/domain/docsummary/b.go", src(module+"/internal/infra/ollama"))                             // R3 infrastructure
	write(t, root, "internal/domain/docsummary/e.go", "package docsummary\n"+strings.Repeat("// line\n", MaxFileLines)) // R5 541 lines
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"R4", "R3", "R1", "R3", "R5"}
	if !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

func TestCheckLayers_ThirdPartyInTheApplicationIsR2(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/app/docsummary/x.go", src("golang.org/x/text"))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 1 || got[0].Rule != "R2" || got[0].Line != 4 {
		t.Fatalf("want one R2 at line 4, got %v %v", got, err)
	}
}

// Test files may import test helpers; they still count for the line limit.
func TestCheckLayers_TestFilesSkipImportRulesButNotTheLineLimit(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/docsummary/a_test.go", src("testing", module+"/internal/infra/ollama"))
	if got, err := CheckLayers(root, DocSummaryRules(module)); err != nil || len(got) != 0 {
		t.Fatalf("a test file import is not checked: %v %v", got, err)
	}
	write(t, root, "internal/domain/docsummary/b_test.go", "package docsummary\n"+strings.Repeat("// line\n", MaxFileLines))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 1 || got[0].Rule != "R5" {
		t.Fatalf("want one R5, got %v %v", got, err)
	}
}

func TestIsStd(t *testing.T) {
	cases := map[string]bool{"fmt": true, "go/parser": true, "net/http": true, "github.com/x/y": false, "golang.org/x/text": false, "gopkg.in/yaml.v3": false}
	for p, want := range cases {
		if got := isStd(p); got != want {
			t.Errorf("isStd(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestCheckLayers_BrokenInputsAreErrors(t *testing.T) {
	if _, err := CheckLayers(t.TempDir(), DocSummaryRules(module)); err == nil {
		t.Fatal("a root without go.mod must be an error")
	}
	root := tree(t)
	write(t, root, "internal/domain/docsummary/bad.go", "package docsummary\n\nimport (\n")
	if _, err := CheckLayers(root, DocSummaryRules(module)); err == nil {
		t.Fatal("a file that does not parse must be an error, not a silent pass")
	}
}
