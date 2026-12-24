package domainmap

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

var planBase = time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

func stamped(key string, age time.Duration, files ...string) StampedScope {
	return StampedScope{ScopeState: ScopeState{WorkspaceID: "ws", ScopeKey: key, FileList: files}, UpdatedAt: planBase.Add(age)}
}

const (
	liveKey = "/repo|go|full"
	wtKey   = "/repo/.ukar/worktrees/x|go|full"
)

func sortedFiles(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// The entity table is keyed (workspace, FQN) and the last analysis overwrites `file`, so
// the same symbol analyzed in the live root and in a worktree sits on ONE row whose file
// is whichever layer wrote last. These two orders are the collision the skip rule rides on.

func TestPlanOrphanRemoval_WorktreeWrittenLastIsBlockedSoItsFilesAreNotClaimed(t *testing.T) {
	live := stamped(liveKey, 0, "/repo/a.go")
	wt := stamped(wtKey, time.Hour, "/repo/.ukar/worktrees/x/a.go", "/repo/.ukar/worktrees/x/only_here.go")

	plan := PlanOrphanRemoval([]StampedScope{live, wt}, []string{wtKey})

	if len(plan.Removable) != 0 || len(plan.Blocked) != 1 || plan.Blocked[0].ScopeKey != wtKey {
		t.Fatalf("a worktree analyzed after the live root must be blocked, got removable=%d blocked=%+v", len(plan.Removable), plan.Blocked)
	}
	if files := plan.Files(); len(files) != 0 {
		t.Fatalf("a blocked layer must claim no file (its row may be the live symbol), got %v", sortedFiles(files))
	}
}

func TestPlanOrphanRemoval_WorktreeWrittenFirstIsRemovableAndClaimsOnlyItsOwnFiles(t *testing.T) {
	wt := stamped(wtKey, 0, "/repo/.ukar/worktrees/x/a.go", "/repo/.ukar/worktrees/x/only_here.go")
	live := stamped(liveKey, time.Hour, "/repo/a.go")

	plan := PlanOrphanRemoval([]StampedScope{live, wt}, []string{wtKey})

	got := sortedFiles(plan.Files())
	want := []string{"/repo/.ukar/worktrees/x/a.go", "/repo/.ukar/worktrees/x/only_here.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	if _, claimed := plan.Files()["/repo/a.go"]; claimed {
		t.Fatal("the live layer's file must never be claimed")
	}
}

func TestPlanOrphanRemoval_AFileAlsoListedByALiveLayerIsNeverClaimed(t *testing.T) {
	live := stamped(liveKey, time.Hour, "/repo/shared.go")
	wt := stamped(wtKey, 0, "/repo/shared.go", "/repo/.ukar/worktrees/x/own.go")

	plan := PlanOrphanRemoval([]StampedScope{live, wt}, []string{wtKey})

	got := sortedFiles(plan.Files())
	if !reflect.DeepEqual(got, []string{"/repo/.ukar/worktrees/x/own.go"}) {
		t.Fatalf("files = %v", got)
	}
}

func TestPlanOrphanRemoval_NoOrphanKeyMeansNothingClaimed(t *testing.T) {
	plan := PlanOrphanRemoval([]StampedScope{stamped(liveKey, 0, "/repo/a.go")}, nil)
	if len(plan.Removable) != 0 || len(plan.Blocked) != 0 || len(plan.Files()) != 0 {
		t.Fatalf("expected an empty plan, got %+v", plan)
	}
	other := PlanOrphanRemoval([]StampedScope{stamped(liveKey, 0, "/repo/a.go")}, []string{"/gone|go|full"})
	if len(other.Removable) != 0 || len(other.Blocked) != 0 {
		t.Fatalf("a key without a stored layer must be ignored, got %+v", other)
	}
}

// The prune and the index must agree on what is removable; this pins PlanOrphanRemoval to
// the two functions the prune used before they were composed here.
func TestPlanOrphanRemoval_AgreesWithTheComposedPrimitives(t *testing.T) {
	states := []StampedScope{
		stamped(liveKey, 2*time.Hour, "/repo/a.go"),
		stamped(wtKey, 0, "/repo/.ukar/worktrees/x/a.go", "/repo/shared.go"),
		stamped("/repo/.ukar/worktrees/y|go|full", 3*time.Hour, "/repo/.ukar/worktrees/y/b.go"),
		stamped("/repo/other|ts|full", time.Hour, "/repo/shared.go"),
	}
	orphanKeys := []string{wtKey, "/repo/.ukar/worktrees/y|go|full"}

	plan := PlanOrphanRemoval(states, orphanKeys)

	var orphans, survivors []StampedScope
	for _, s := range states {
		if s.ScopeKey == wtKey || s.ScopeKey == "/repo/.ukar/worktrees/y|go|full" {
			orphans = append(orphans, s)
		} else {
			survivors = append(survivors, s)
		}
	}
	wantRemovable, wantBlocked := PlanOrphanPrune(orphans, survivors)
	if !reflect.DeepEqual(plan.Removable, wantRemovable) || !reflect.DeepEqual(plan.Blocked, wantBlocked) {
		t.Fatalf("plan diverges from PlanOrphanPrune:\n got  %+v / %+v\n want %+v / %+v", plan.Removable, plan.Blocked, wantRemovable, wantBlocked)
	}
}
