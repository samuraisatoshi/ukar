package archtest

import (
	"reflect"
	"strings"
	"testing"
)

// The adapters of the docsummary context follow rule R6. This test covers the infra folder with temporary trees.

func TestInfraRule_CleanAdaptersPass(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/docsummary/gosections/a.go", src("go/parser", "go/ast", module+"/internal/domain/docsummary"))
	write(t, root, "internal/infra/docsummary/support/b.go", src("container/list", module+"/internal/domain/docsummary", module+"/internal/domain/ste"))
	write(t, root, "internal/infra/docsummary/model/c.go", src("context", module+"/internal/domain/docsummary", module+"/internal/domain/inference"))
	write(t, root, "internal/infra/docsummary/guard/d.go", src("strings", module+"/internal/domain/docsummary", module+"/internal/domain/filemanager"))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 0 {
		t.Fatalf("clean adapters: want no violation, got %v %v", got, err)
	}
}

// One deliberate violation per rule: the four must be reported, in file order, each with its rule id.
func TestInfraRule_FourDeliberateViolations(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/docsummary/a/a.go", src(module+"/internal/app/docsummary"))                           // R4 the application is not an adapter dependency
	write(t, root, "internal/infra/docsummary/b/b.go", src(module+"/internal/infra/docsummary/support"))                 // R3 another adapter
	write(t, root, "internal/infra/docsummary/c/c.go", src("github.com/x/y"))                                            // R6 third party
	write(t, root, "internal/infra/docsummary/d/d.go", "package docsummary\n"+strings.Repeat("// line\n", MaxFileLines)) // R5 541 lines
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"R4", "R3", "R6", "R5"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

// An adapter may not import another context of the module, even a domain package that the rule does not list.
func TestInfraRule_AnotherDomainPackageIsR4(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/docsummary/x/x.go", src(module+"/internal/domain/kanban"))
	got, err := CheckLayers(root, DocSummaryRules(module))
	if err != nil || len(got) != 1 || got[0].Rule != "R4" || got[0].Line != 4 {
		t.Fatalf("want one R4 at line 4, got %v %v", got, err)
	}
}

func TestInfraRule_RuleListNamesTheInfraFolder(t *testing.T) {
	for _, r := range DocSummaryRules(module) {
		if r.Name == "R6" && r.Dir == "internal/infra/docsummary" && len(r.AllowedInternal) == 4 {
			return
		}
	}
	t.Fatal("DocSummaryRules has no R6 rule for internal/infra/docsummary with 4 allowed domain paths")
}
