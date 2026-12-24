package archtest

import (
	"reflect"
	"testing"
)

// The agentrules context follows its layer rules on the real tree (CD-AGENT-RULES-SINGLE-SOURCE).
func TestAgentRulesLayers_RealTree(t *testing.T) {
	root := repoRoot(t)
	mod, err := ModulePath(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := CheckLayers(root, AgentRulesRules(mod))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Error(v.String())
	}
}

// One deliberate violation in each layer: the rules are not empty. The module is the one of the fixture.
func TestAgentRulesLayers_DeliberateViolationsAreFound(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/agentrules/a.go", src("github.com/x/y"))                 // third party in the domain
	write(t, root, "internal/app/agentrules/b.go", src(module+"/internal/infra/agentrules")) // the application imports an adapter
	write(t, root, "internal/infra/agentrules/c.go", src(module+"/internal/app/agentrules")) // an adapter imports the application
	got, err := CheckLayers(root, AgentRulesRules(module))
	if err != nil {
		t.Fatal(err)
	}
	// The violations come in file order: the application, the domain, then the adapter.
	if want := []string{"R3", "AR1", "R4"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

func TestAgentRulesLayers_CleanTreePasses(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/agentrules/a.go", src("regexp", "strings"))
	write(t, root, "internal/app/agentrules/b.go", src("context", module+"/internal/domain/agentrules"))
	write(t, root, "internal/infra/agentrules/c.go", src("os", module+"/internal/domain/agentrules"))
	if got, err := CheckLayers(root, AgentRulesRules(module)); err != nil || len(got) != 0 {
		t.Fatalf("clean tree: want no violation, got %v %v", got, err)
	}
}

func TestAgentRulesLayers_RuleListNamesTheThreeFolders(t *testing.T) {
	var dirs []string
	for _, r := range AgentRulesRules(module) {
		dirs = append(dirs, r.Dir)
	}
	want := []string{"internal/domain/agentrules", "internal/app/agentrules", "internal/infra/agentrules"}
	if !reflect.DeepEqual(dirs, want) {
		t.Fatalf("dirs = %v, want %v", dirs, want)
	}
}
