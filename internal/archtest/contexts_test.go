package archtest

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The committed inventory and the folder tree name the same contexts and technical packages.
func TestInventory_MatchesTheRepoContexts(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	found, err := DiscoverContexts(root)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := ReadInventory("contexts.txt")
	if err != nil {
		t.Fatal(err)
	}
	missing, stale := inv.Drift(found)
	if len(missing) > 0 {
		t.Errorf("folders not in contexts.txt, add each as context or technical: %v", missing)
	}
	if len(stale) > 0 {
		t.Errorf("contexts.txt names with no folder, remove them: %v", stale)
	}
}

func TestDiscoverContexts_EmptyTreeIsAnError(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/onlydocs/README.md", "no Go here\n")
	if _, err := DiscoverContexts(root); err == nil || !strings.Contains(err.Error(), "no bounded context") {
		t.Fatalf("want the no bounded context error, got %v", err)
	}
}

// A context is merged by name across the roots. A folder with Go only under testdata is no context, and a
// testdata folder at a root is never a context. A Go file in a sub-folder makes its parent a context.
func TestDiscoverContexts_MergesByNameAndSkipsTestdata(t *testing.T) {
	root := tree(t)
	write(t, root, "internal/domain/order/a.go", "package order\n")
	write(t, root, "internal/app/order/b.go", "package order\n")
	write(t, root, "internal/infra/billing/pg/c.go", "package pg\n")
	write(t, root, "internal/domain/fixtures/testdata/x.go", "package x\n")
	write(t, root, "internal/app/testdata/y.go", "package y\n")
	got, err := DiscoverContexts(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"billing", "order"}; !reflect.DeepEqual(got, want) {
		t.Errorf("DiscoverContexts = %v, want %v", got, want)
	}
}

func TestInventory_DriftInBothDirections(t *testing.T) {
	inv := Inventory{Contexts: []string{"order", "gone"}, Technical: []string{"postgres"}}
	missing, stale := inv.Drift([]string{"billing", "order", "postgres"})
	if !reflect.DeepEqual(missing, []string{"billing"}) || !reflect.DeepEqual(stale, []string{"gone"}) {
		t.Errorf("Drift = missing %v, stale %v; want [billing] and [gone]", missing, stale)
	}
}

func TestReadInventory_RejectsBadLines(t *testing.T) {
	cases := map[string]string{
		"duplicate":         "context a\ntechnical a reason\n",
		"technical no why":  "technical pg\n",
		"unknown kind":      "module a\n",
		"kind with no name": "context\n",
	}
	for name, body := range cases {
		root := t.TempDir()
		write(t, root, "inv.txt", body)
		if _, err := ReadInventory(filepath.Join(root, "inv.txt")); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	root := t.TempDir()
	write(t, root, "inv.txt", "# header\n\ncontext b\ncontext a\ntechnical pg Postgres adapters\n")
	inv, err := ReadInventory(filepath.Join(root, "inv.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (Inventory{Contexts: []string{"a", "b"}, Technical: []string{"pg"}}); !reflect.DeepEqual(inv, want) {
		t.Errorf("ReadInventory = %+v, want %+v", inv, want)
	}
}

// The generic rules give each layer its own rule id, and only the adapter may import a third-party package.
func TestRulesFor_GenericContext(t *testing.T) {
	root := tree(t)
	m := module + "/internal/"
	write(t, root, "internal/domain/order/a.go", src("fmt", m+"domain/order/money", m+"domain/billing", "github.com/x/y", m+"infra/postgres",
		m+"domain/shared", m+"infra/httputil"))
	write(t, root, "internal/app/order/b.go", src(m+"domain/order", m+"app/order/q", m+"app/billing", "github.com/x/y", m+"domain/shared/ids"))
	write(t, root, "internal/infra/order/c.go", src(m+"domain/order", m+"app/order", "github.com/jackc/pgx/v5", m+"infra/httputil",
		m+"domain/shared", m+"infra/postgres"))
	write(t, root, "internal/infra/httpapi/order/d.go", src(m+"app/order", m+"infra/httputil", "github.com/x/y", m+"infra/postgres"))
	write(t, root, "internal/domain/order/long.go", "package order\n"+strings.Repeat("\n", MaxFileLines))
	// shared is the kernel and httputil a helper: the kernel is open to all layers, the helper only to the adapter.
	got, err := CheckLayers(root, RulesFor(module, "order", []string{"shared", "httputil"}))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, v := range got {
		keys = append(keys, v.Rule+" "+filepath.Base(v.File)+" "+v.Detail)
	}
	want := []string{
		"R4 a.go imports another context: github.com/samuraisatoshi/ukar/internal/domain/billing",
		"R1 a.go imports a third-party package: github.com/x/y",
		"R3 a.go imports infrastructure: github.com/samuraisatoshi/ukar/internal/infra/postgres",
		"R5 long.go file has 541 lines, the limit is 540",
		"R4 b.go imports another context: github.com/samuraisatoshi/ukar/internal/app/billing",
		"R2 b.go imports a third-party package: github.com/x/y",
		"R7 d.go imports a third-party package: github.com/x/y",
		"R3 d.go imports infrastructure: github.com/samuraisatoshi/ukar/internal/infra/postgres",
		"R3 c.go imports infrastructure: github.com/samuraisatoshi/ukar/internal/infra/postgres",
		"R3 a.go imports infrastructure: github.com/samuraisatoshi/ukar/internal/infra/httputil",
	}
	if !sameSet(keys, want) {
		t.Errorf("violations:\n got  %q\n want %q", keys, want)
	}
}

func TestRulesFor_KeepsTheOwnRuleSets(t *testing.T) {
	for ctx, want := range map[string][]Rule{
		"docsummary": DocSummaryRules(module), "memoryindex": MemoryIndexRules(module), "agentrules": AgentRulesRules(module),
	} {
		if got := RulesFor(module, ctx, []string{"shared"}); !reflect.DeepEqual(got, want) {
			t.Errorf("RulesFor(%s) is not its own rule set", ctx)
		}
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	count := map[string]int{}
	for _, s := range a {
		count[s]++
	}
	for _, s := range b {
		count[s]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}
