package domainmap_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.

func key(root, lang string, mode domainmap.ExtractMode) string {
	return domainmap.ComputeScopeKey(root, lang, mode)
}

func TestScopeKeyParts(t *testing.T) {
	cases := []struct {
		name     string
		key      string
		wantOK   bool
		wantRoot string
		wantLang string
		wantMode domainmap.ExtractMode
	}{
		{"regular", key("/repo/backend", "go", domainmap.ExtractModeSyntax), true, "/repo/backend", "go", domainmap.ExtractModeSyntax},
		{"all languages", key("/repo/backend", "", domainmap.ExtractModeSyntax), true, "/repo/backend", "", domainmap.ExtractModeSyntax},
		{"root with a pipe", key("/repo/a|b", "go", domainmap.ExtractModeSyntax), true, "/repo/a|b", "go", domainmap.ExtractModeSyntax},
		{"legacy empty key", "", false, "", "", ""},
		{"single pipe", "x|syntax", false, "", "", ""},
		{"empty root", "|go|syntax", false, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, lang, mode, ok := domainmap.ScopeKeyParts(tc.key)
			if ok != tc.wantOK || root != tc.wantRoot || lang != tc.wantLang || mode != tc.wantMode {
				t.Fatalf("ScopeKeyParts(%q) = (%q,%q,%q,%v), want (%q,%q,%q,%v)",
					tc.key, root, lang, mode, ok, tc.wantRoot, tc.wantLang, tc.wantMode, tc.wantOK)
			}
		})
	}
}

func TestOrphanScopeKeys_OnlyUnregisteredRootsAreOrphan(t *testing.T) {
	syntax, semantic := domainmap.ExtractModeSyntax, domainmap.ExtractModeTypeCheck
	keys := []string{
		key("/repo/backend", "go", syntax),
		key("/repo/backend", "go", semantic),
		key("/repo/backend", "", syntax),
		key("/repo/.ukar/worktrees/CD-1", "go", syntax),
		key("/repo/.ukar/worktrees/CD-2", "", syntax),
	}
	got := domainmap.OrphanScopeKeys(keys, []string{"/repo/backend", "/repo"})
	want := []string{
		key("/repo/.ukar/worktrees/CD-1", "go", syntax),
		key("/repo/.ukar/worktrees/CD-2", "", syntax),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orphans = %v, want %v", got, want)
	}
}

func TestOrphanScopeKeys_WorkspaceDirectoryLayerAndLegacyLayerAreKept(t *testing.T) {
	keys := []string{
		key("/repo", "", domainmap.ExtractModeSyntax),
		"",
		key("/gone", "go", domainmap.ExtractModeSyntax),
	}
	// No registered root at all: only the workspace directory is supplied.
	got := domainmap.OrphanScopeKeys(keys, []string{"/repo"})
	want := []string{key("/gone", "go", domainmap.ExtractModeSyntax)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("orphans = %v, want %v (workspace-directory and legacy layers must be kept)", got, want)
	}
}

func TestOrphanScopeKeys_SamePathUnderTwoLanguages(t *testing.T) {
	syntax := domainmap.ExtractModeSyntax
	keys := []string{key("/repo/api", "go", syntax), key("/repo/api", "typescript", syntax)}

	// Both registrations present, one registration left, and none left.
	for _, tc := range []struct {
		name       string
		registered []string
		want       int
	}{
		{"both registered", []string{"/repo/api", "/repo/api"}, 0},
		{"one registration removed", []string{"/repo/api"}, 0},
		{"both removed", nil, 2},
	} {
		if got := domainmap.OrphanScopeKeys(keys, tc.registered); len(got) != tc.want {
			t.Errorf("%s: %d orphans (%v), want %d", tc.name, len(got), got, tc.want)
		}
	}
}

func TestOrphanScopeKeys_PathSpellingAndCase(t *testing.T) {
	keys := []string{key("/Repo/Backend", "go", domainmap.ExtractModeSyntax)}
	for _, registered := range []string{"/repo/backend", "/repo/backend/", "/REPO/BACKEND", "/repo/./backend"} {
		if got := domainmap.OrphanScopeKeys(keys, []string{registered}); len(got) != 0 {
			t.Errorf("registered %q must match the layer, got orphans %v", registered, got)
		}
	}
}

func TestOrphanScopeKeys_ResolvedFormCountsAsRegistered(t *testing.T) {
	// The layer stores the symlink-resolved path; the caller supplies both the
	// typed and the resolved form of the registered root.
	keys := []string{key("/real/backend", "go", domainmap.ExtractModeSyntax)}
	if got := domainmap.OrphanScopeKeys(keys, []string{"/link/backend", "/real/backend"}); len(got) != 0 {
		t.Fatalf("resolved form of a registered root must keep the layer, got %v", got)
	}
	if got := domainmap.OrphanScopeKeys(keys, []string{"/link/backend"}); len(got) != 1 {
		t.Fatalf("without the resolved form the layer is unrelated and orphan, got %v", got)
	}
}

func scope(k string, files ...string) domainmap.ScopeState {
	return domainmap.ScopeState{WorkspaceID: "ws", ScopeKey: k, FileList: files}
}

func TestExclusiveLayerFiles_SurvivingLayerKeepsSharedFiles(t *testing.T) {
	// "syntax" sorts before "type_check", so kSyn is the first orphan layer.
	kSyn := key("/gone", "go", domainmap.ExtractModeSyntax)
	kType := key("/gone", "go", domainmap.ExtractModeTypeCheck)

	orphans := []domainmap.ScopeState{scope(kType, "b.go", "d.go"), scope(kSyn, "a.go", "b.go", "c.go")}
	surviving := []domainmap.ScopeState{scope(key("/repo", "", domainmap.ExtractModeSyntax), "c.go", "d.go")}

	got := domainmap.ExclusiveLayerFiles(orphans, surviving)

	// c.go and d.go are listed by a surviving layer and are never returned;
	// b.go is shared by two orphan layers and is returned once, for kSyn.
	if !reflect.DeepEqual(got[kSyn], []string{"a.go", "b.go"}) {
		t.Errorf("first orphan layer files = %v, want [a.go b.go]", got[kSyn])
	}
	if files, ok := got[kType]; !ok || len(files) != 0 {
		t.Errorf("second orphan layer must be present with no files, got %v ok=%v", files, ok)
	}
}

func TestExclusiveLayerFiles_NoSurvivorsAndEmptyLists(t *testing.T) {
	orphans := []domainmap.ScopeState{scope("/x|go|syntax", "a.go", "a.go"), scope("/y|go|syntax")}
	got := domainmap.ExclusiveLayerFiles(orphans, nil)
	if !reflect.DeepEqual(got["/x|go|syntax"], []string{"a.go"}) {
		t.Errorf("duplicates inside one list must collapse, got %v", got["/x|go|syntax"])
	}
	if files, ok := got["/y|go|syntax"]; !ok || len(files) != 0 {
		t.Errorf("a layer with no files must still be present and empty, got %v ok=%v", files, ok)
	}
}

func TestOrphanPruneReport_FinalizeSortsAndTotals(t *testing.T) {
	b := domainmap.NewPrunedLayer(key("/b", "go", domainmap.ExtractModeSyntax))
	b.Files, b.Entities, b.Relations = 2, 10, 5
	a := domainmap.NewPrunedLayer(key("/a", "", domainmap.ExtractModeTypeCheck))
	a.Files, a.Entities, a.Relations = 1, 3, 0
	r := domainmap.OrphanPruneReport{WorkspaceID: "ws", Layers: []domainmap.PrunedLayer{b, a}}
	r.Finalize()

	if r.Layers[0].Root != "/a" || r.Layers[0].Language != "" || r.Layers[0].Mode != domainmap.ExtractModeTypeCheck {
		t.Errorf("layers must be sorted by key and carry parsed parts, got %+v", r.Layers)
	}
	if r.Files != 3 || r.Entities != 13 || r.Relations != 5 {
		t.Errorf("totals = %d/%d/%d, want 3/13/5", r.Files, r.Entities, r.Relations)
	}
}

func stamped(k string, at time.Time, files ...string) domainmap.StampedScope {
	return domainmap.StampedScope{ScopeState: domainmap.ScopeState{WorkspaceID: "ws", ScopeKey: k, FileList: files}, UpdatedAt: at}
}

// An orphan layer analyzed AFTER a survivor may own the rows of FQNs shared
// with that survivor (the last analysis wins the row), so it is blocked until
// every live survivor has been analyzed after it.
func TestPlanOrphanPrune_BlockedUntilSurvivorsAreNewer(t *testing.T) {
	t0 := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	orphanKey := key("/repo/.ukar/worktrees/W", "go", domainmap.ExtractModeSyntax)
	oldLive := key("/repo", "go", domainmap.ExtractModeSyntax)
	newLive := key("/repo/api", "go", domainmap.ExtractModeSyntax)

	orphans := []domainmap.StampedScope{stamped(orphanKey, t0.Add(10*24*time.Hour), "w.go")}
	survivors := []domainmap.StampedScope{
		stamped(oldLive, t0, "a.go"),                      // analyzed before the orphan: stale
		stamped(newLive, t0.Add(20*24*time.Hour), "b.go"), // analyzed after the orphan: fine
	}

	removable, blocked := domainmap.PlanOrphanPrune(orphans, survivors)
	if len(removable) != 0 || len(blocked) != 1 {
		t.Fatalf("removable=%d blocked=%d, want the orphan blocked", len(removable), len(blocked))
	}
	if blocked[0].Root != "/repo/.ukar/worktrees/W" || len(blocked[0].Reanalyze) != 1 || blocked[0].Reanalyze[0].Root != "/repo" {
		t.Errorf("blocked = %+v, want it to name the stale survivor /repo to re-analyze", blocked[0])
	}

	// After /repo is re-analyzed (now newer than the orphan) the layer is removable.
	survivors[0] = stamped(oldLive, t0.Add(30*24*time.Hour), "a.go")
	removable, blocked = domainmap.PlanOrphanPrune(orphans, survivors)
	if len(removable) != 1 || len(blocked) != 0 {
		t.Fatalf("removable=%d blocked=%d, want the orphan removable once survivors are newer", len(removable), len(blocked))
	}
}

func TestPlanOrphanPrune_LegacyAndEmptySurvivorsNeverBlock(t *testing.T) {
	t0 := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	orphans := []domainmap.StampedScope{stamped(key("/gone", "go", domainmap.ExtractModeSyntax), t0.Add(time.Hour), "g.go")}
	survivors := []domainmap.StampedScope{
		stamped("", t0, "legacy.go"),                                 // legacy layer: dead data, cannot be re-analyzed
		stamped(key("/repo", "go", domainmap.ExtractModeSyntax), t0), // lists no files: cannot own an entity
		stamped(key("/repo", "", domainmap.ExtractModeSyntax), t0.Add(2*time.Hour), "a.go"),
	}
	removable, blocked := domainmap.PlanOrphanPrune(orphans, survivors)
	if len(removable) != 1 || len(blocked) != 0 {
		t.Fatalf("removable=%d blocked=%d, want removable", len(removable), len(blocked))
	}
}

func TestPlanOrphanPrune_EqualTimestampBlocks(t *testing.T) {
	at := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	orphans := []domainmap.StampedScope{stamped(key("/gone", "go", domainmap.ExtractModeSyntax), at, "g.go")}
	survivors := []domainmap.StampedScope{stamped(key("/repo", "go", domainmap.ExtractModeSyntax), at, "a.go")}
	if removable, blocked := domainmap.PlanOrphanPrune(orphans, survivors); len(removable) != 0 || len(blocked) != 1 {
		t.Fatalf("a survivor that is not strictly newer must block, got removable=%d blocked=%d", len(removable), len(blocked))
	}
}

func TestPlanOrphanPrune_OlderAndNewerOrphansAreJudgedSeparately(t *testing.T) {
	t0 := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	older := key("/gone-old", "go", domainmap.ExtractModeSyntax)
	newer := key("/gone-new", "go", domainmap.ExtractModeSyntax)
	orphans := []domainmap.StampedScope{stamped(newer, t0.Add(48*time.Hour), "n.go"), stamped(older, t0.Add(time.Hour), "o.go")}
	survivors := []domainmap.StampedScope{stamped(key("/repo", "go", domainmap.ExtractModeSyntax), t0.Add(24*time.Hour), "a.go")}

	removable, blocked := domainmap.PlanOrphanPrune(orphans, survivors)
	if len(removable) != 1 || removable[0].ScopeKey != older || len(blocked) != 1 || blocked[0].ScopeKey != newer {
		t.Fatalf("removable=%v blocked=%v, want only the older orphan removable", removable, blocked)
	}
}
