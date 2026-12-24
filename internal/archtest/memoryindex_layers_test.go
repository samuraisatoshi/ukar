package archtest

import (
	"reflect"
	"strings"
	"testing"
)

// The memoryindex context follows its layer rules on the real tree (CD-AGENT-RULES-SINGLE-SOURCE).
func TestMemoryIndexLayers_RealTree(t *testing.T) {
	root := repoRoot(t)
	mod, err := ModulePath(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := CheckLayers(root, MemoryIndexRules(mod))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Error(v.String())
	}
}

// One deliberate violation in each layer: the rules are not empty.
func TestMemoryIndexLayers_DeliberateViolationsAreFound(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/memoryindex/a.go", src("github.com/x/y"))                  // third party in the domain
	write(t, root, "internal/app/memoryindex/b.go", src(module+"/internal/infra/memoryindex")) // the application imports an adapter
	write(t, root, "internal/infra/memoryindex/c.go", src(module+"/internal/app/memoryindex")) // an adapter imports the application
	got, err := CheckLayers(root, MemoryIndexRules(module))
	if err != nil {
		t.Fatal(err)
	}
	// The violations come in file order: the application, the domain, then the adapter.
	if want := []string{"R3", "MI1", "R4"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

func TestMemoryIndexLayers_CleanTreePasses(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/memoryindex/a.go", src("strings", "math"))
	write(t, root, "internal/app/memoryindex/b.go", src("context", module+"/internal/domain/memoryindex"))
	write(t, root, "internal/infra/memoryindex/c.go", src("os", "net/http", module+"/internal/domain/memoryindex"))
	if got, err := CheckLayers(root, MemoryIndexRules(module)); err != nil || len(got) != 0 {
		t.Fatalf("clean tree: want no violation, got %v %v", got, err)
	}
}

func TestMemoryIndexLayers_RuleListNamesTheFourFolders(t *testing.T) {
	var dirs []string
	for _, r := range MemoryIndexRules(module) {
		dirs = append(dirs, r.Dir)
	}
	want := []string{"internal/domain/memoryindex", "internal/app/memoryindex", "internal/infra/memoryindex", "internal/infra/httpapi/memory"}
	if !reflect.DeepEqual(dirs, want) {
		t.Fatalf("dirs = %v, want %v", dirs, want)
	}
}

// The HTTP adapter of the memory tools follows rule MI4: one deliberate violation of each kind is found.
func TestMemoryIndexLayers_HTTPAdapterViolationsAreFound(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/httpapi/memory/a.go", src(module+"/internal/infra/memoryindex"))                    // another adapter of the context
	write(t, root, "internal/infra/httpapi/memory/b.go", src(module+"/internal/infra/postgres"))                       // another infra package
	write(t, root, "internal/infra/httpapi/memory/c.go", src(module+"/internal/domain/kanban"))                        // another context
	write(t, root, "internal/infra/httpapi/memory/d.go", src("github.com/x/y"))                                        // a third party
	write(t, root, "internal/infra/httpapi/memory/e.go", "package memory\n"+strings.Repeat("// line\n", MaxFileLines)) // 541 lines
	got, err := CheckLayers(root, MemoryIndexRules(module))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"R3", "R3", "R4", "MI4", "R5"}; !reflect.DeepEqual(rulesOf(got), want) {
		t.Fatalf("rules = %v, want %v\n%v", rulesOf(got), want, got)
	}
}

func TestMemoryIndexLayers_HTTPAdapterCleanTreePasses(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/infra/httpapi/memory/a.go", src("encoding/json", "net/http",
		module+"/internal/app/memoryindex", module+"/internal/domain/memoryindex", module+"/internal/infra/httputil"))
	if got, err := CheckLayers(root, MemoryIndexRules(module)); err != nil || len(got) != 0 {
		t.Fatalf("clean tree: want no violation, got %v %v", got, err)
	}
}
