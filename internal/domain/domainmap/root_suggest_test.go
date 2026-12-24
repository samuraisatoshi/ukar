package domainmap

import (
	"sort"
	"testing"
	"testing/fstest"
)

// mapFile is a tiny helper for fstest entries.
func f(content string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(content)} }

// ukarFixture mirrors the UKAR polyglot layout the AC names: a repo-root go.mod
// with Go source under internal/ and cmd/, plus three nested TypeScript
// packages. Expected roots: internal, cmd (Go, module split around the nested
// TS) and ukar-web, ukar-mcp, viewer (TypeScript), with no overlapping pair.
func ukarFixture() fstest.MapFS {
	return fstest.MapFS{
		"go.mod":                     f("module ukar-core\n"),
		"internal/app/service.go":    f("package app\n"),
		"internal/domain/entity.go":  f("package domain\n"),
		"cmd/ukar-core/main.go":       f("package main\n"),
		"ukar-web/package.json":       f("{}"),
		"ukar-web/tsconfig.json":      f("{}"),
		"ukar-web/src/index.ts":       f("export {}\n"),
		"ukar-mcp/package.json":       f("{}"),
		"ukar-mcp/tsconfig.json":      f("{}"),
		"ukar-mcp/src/server.ts":      f("export {}\n"),
		"viewer/package.json":        f("{}"),
		"viewer/tsconfig.json":       f("{}"),
		"viewer/pages/index.tsx":     f("export default 1\n"),
		"node_modules/dep/package.json": f("{}"), // must be pruned
		"vendor/x/y.go":                 f("package y\n"), // must be pruned
		"README.md":                     f("# ukar\n"),
	}
}

func paths(sugs []RootSuggestion) []string {
	out := make([]string, len(sugs))
	for i, s := range sugs {
		out[i] = s.Path
	}
	sort.Strings(out)
	return out
}

func langOf(sugs []RootSuggestion, p string) string {
	for _, s := range sugs {
		if s.Path == p {
			return s.Language
		}
	}
	return ""
}

func TestSuggestRoots_UKARPolyglot(t *testing.T) {
	sugs, err := SuggestRoots(ukarFixture(), SuggestOptions{})
	if err != nil {
		t.Fatalf("SuggestRoots: %v", err)
	}
	got := paths(sugs)
	want := []string{"cmd", "internal", "ukar-mcp", "ukar-web", "viewer"}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	}
	// Languages.
	for _, p := range []string{"internal", "cmd"} {
		if l := langOf(sugs, p); l != LangGo {
			t.Errorf("%s language = %q, want go", p, l)
		}
	}
	for _, p := range []string{"ukar-web", "ukar-mcp", "viewer"} {
		if l := langOf(sugs, p); l != LangTypeScript {
			t.Errorf("%s language = %q, want typescript", p, l)
		}
	}
	// Disjoint: no pair overlaps.
	assertDisjoint(t, sugs)
	// Names valid and unique.
	assertValidUniqueNames(t, sugs)
}

func TestSuggestRoots_PureGoRepo(t *testing.T) {
	fs := fstest.MapFS{
		"go.mod":       f("module solo\n"),
		"main.go":      f("package main\n"),
		"pkg/util.go":  f("package pkg\n"),
	}
	sugs, err := SuggestRoots(fs, SuggestOptions{})
	if err != nil {
		t.Fatalf("SuggestRoots: %v", err)
	}
	if len(sugs) != 1 || sugs[0].Path != "." || sugs[0].Language != LangGo {
		t.Fatalf("pure Go repo = %+v, want single root '.' go", sugs)
	}
	if sugs[0].Name != "root" {
		t.Errorf("name = %q, want root", sugs[0].Name)
	}
	assertValidUniqueNames(t, sugs)
}

func TestSuggestRoots_NestedForeignIsDisjoint(t *testing.T) {
	// A monorepo-style nested package.json under another package.json: only
	// the ancestor becomes a root, so the set stays disjoint.
	fs := fstest.MapFS{
		"package.json":                  f("{}"),
		"tsconfig.json":                 f("{}"),
		"src/index.ts":                  f("export {}\n"),
		"packages/pkg-a/package.json":   f("{}"),
		"packages/pkg-a/src/a.ts":       f("export {}\n"),
	}
	sugs, err := SuggestRoots(fs, SuggestOptions{})
	if err != nil {
		t.Fatalf("SuggestRoots: %v", err)
	}
	if len(sugs) != 1 || sugs[0].Path != "." {
		t.Fatalf("nested-foreign = %v, want single root '.'", paths(sugs))
	}
	assertDisjoint(t, sugs)
}

func TestSuggestRoots_NestedGoModuleSeparate(t *testing.T) {
	// An independent nested Go module beside a TS package under a repo-root
	// go.mod: internal (split) + tool (nested module) + web (TS), disjoint.
	fs := fstest.MapFS{
		"go.mod":                 f("module root\n"),
		"internal/app/x.go":      f("package app\n"),
		"tool/go.mod":            f("module tool\n"),
		"tool/main.go":           f("package main\n"),
		"web/package.json":       f("{}"),
		"web/tsconfig.json":      f("{}"),
		"web/src/i.ts":           f("export {}\n"),
	}
	sugs, err := SuggestRoots(fs, SuggestOptions{})
	if err != nil {
		t.Fatalf("SuggestRoots: %v", err)
	}
	got := paths(sugs)
	want := []string{"internal", "tool", "web"}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paths = %v, want %v", got, want)
		}
	}
	assertDisjoint(t, sugs)
	assertValidUniqueNames(t, sugs)
}

func TestSuggestRoots_IgnoreDirsPruned(t *testing.T) {
	fs := fstest.MapFS{
		"web/package.json":              f("{}"),
		"web/node_modules/x/package.json": f("{}"),
		"web/dist/bundle.js":            f("{}"),
	}
	sugs, _ := SuggestRoots(fs, SuggestOptions{})
	if len(sugs) != 1 || sugs[0].Path != "web" {
		t.Fatalf("ignore-dirs = %v, want single root 'web'", paths(sugs))
	}
}

func assertDisjoint(t *testing.T, sugs []RootSuggestion) {
	t.Helper()
	for i := 0; i < len(sugs); i++ {
		for j := i + 1; j < len(sugs); j++ {
			if PathsOverlap(absFor(sugs[i].Path), absFor(sugs[j].Path)) {
				t.Errorf("overlap: %q and %q", sugs[i].Path, sugs[j].Path)
			}
		}
	}
}

func assertValidUniqueNames(t *testing.T, sugs []RootSuggestion) {
	t.Helper()
	seen := map[string]bool{}
	for _, s := range sugs {
		if _, err := NewDomainRoot("ws", s.Name, "/abs/"+s.Path, s.Language); err != nil {
			t.Errorf("name %q invalid: %v", s.Name, err)
		}
		if seen[s.Name] {
			t.Errorf("duplicate name %q", s.Name)
		}
		seen[s.Name] = true
	}
}
