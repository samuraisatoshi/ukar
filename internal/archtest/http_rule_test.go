package archtest

import (
	"reflect"
	"strings"
	"testing"
)

// The HTTP adapter of the docsummary context follows rule R7. These tests cover its folder with temporary trees.

func TestHTTPRule_CleanAdapterPasses(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/httpapi/docsummary/a.go", src("encoding/json", "net/http",
		module+"/internal/app/docsummary", module+"/internal/domain/docsummary", module+"/internal/infra/httputil"))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 0 {
		t.Fatalf("clean HTTP adapter: want no violation, got %v %v", got, err)
	}
}

// Five deliberate violations: they must be reported in file order, each with its rule id.
func TestHTTPRule_FiveDeliberateViolations(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/httpapi/docsummary/a.go", src(module+"/internal/infra/postgres"))                           // R3 another infra package
	write(t, root, "internal/infra/httpapi/docsummary/b.go", src(module+"/internal/infra/docsummary/source"))                  // R3 an adapter of the context
	write(t, root, "internal/infra/httpapi/docsummary/c.go", src(module+"/internal/domain/kanban"))                            // R4 another context
	write(t, root, "internal/infra/httpapi/docsummary/d.go", src("github.com/x/y"))                                            // R7 third party
	write(t, root, "internal/infra/httpapi/docsummary/e.go", "package docsummary\n"+strings.Repeat("// line\n", MaxFileLines)) // R5 541 lines
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"R3", "R3", "R4", "R7", "R5"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

// The allowance of one infra helper must not open the other infra packages, and it must not leak to the other rules.
func TestHTTPRule_AllowanceOfOneInfraPackageStaysNarrow(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/app/docsummary/x.go", src(module+"/internal/infra/httputil"))
	write(t, root, "internal/infra/docsummary/support/y.go", src(module+"/internal/infra/httputil"))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"R3", "R3"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("the application and the adapters may not import httputil: rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

func TestHTTPRule_RuleListNamesTheHTTPFolder(t *testing.T) {
	for _, r := range DocSummaryRules(module) {
		if r.Name == "R7" && r.Dir == "internal/infra/httpapi/docsummary" && len(r.AllowedInternal) == 3 {
			return
		}
	}
	t.Fatal("DocSummaryRules has no R7 rule for internal/infra/httpapi/docsummary with 3 allowed paths")
}
