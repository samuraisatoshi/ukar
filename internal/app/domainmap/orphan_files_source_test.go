package dmapp_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Rules under test: 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decision 1).

type stampReader struct {
	calls  *orphanCalls
	states []domainmap.StampedScope
	err    error
}

func (f *stampReader) ListStamped(context.Context, string) ([]domainmap.StampedScope, error) {
	f.calls.order = append(f.calls.order, "stamps")
	return f.states, f.err
}

var srcBase = time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

func layer(root string, age time.Duration, files ...string) domainmap.StampedScope {
	return domainmap.StampedScope{
		ScopeState: domainmap.ScopeState{WorkspaceID: "ws", ScopeKey: layerKey(root), FileList: files},
		UpdatedAt:  srcBase.Add(age),
	}
}

func sourceService(states []domainmap.StampedScope, registered ...string) (*dmapp.OrphanScopeService, *stampReader, *orphanCalls) {
	fx := newOrphanFixture(nil, registered, "/repo")
	stamps := &stampReader{calls: fx.calls, states: states}
	svc := fx.service()
	svc.SetScopeStampReader(stamps)
	return svc, stamps, fx.calls
}

func sortedSet(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func TestRemovableOrphanFiles_AnOlderUnregisteredWorktreeClaimsItsOwnFilesOnly(t *testing.T) {
	states := []domainmap.StampedScope{
		layer("/repo", time.Hour, "/repo/a.go"),
		layer("/repo/.ukar/worktrees/CD-1", 0, "/repo/.ukar/worktrees/CD-1/a.go", "/repo/.ukar/worktrees/CD-1/b.go"),
	}
	svc, _, _ := sourceService(states, "/repo")

	got, err := svc.RemovableOrphanFiles(context.Background(), "ws")
	if err != nil {
		t.Fatalf("RemovableOrphanFiles: %v", err)
	}
	want := []string{"/repo/.ukar/worktrees/CD-1/a.go", "/repo/.ukar/worktrees/CD-1/b.go"}
	if !reflect.DeepEqual(sortedSet(got), want) {
		t.Fatalf("files = %v, want %v", sortedSet(got), want)
	}
}

// The entity of a symbol analyzed in the live root and in a worktree is ONE row whose file is
// the last writer's. A worktree written last must therefore claim nothing.
func TestRemovableOrphanFiles_AWorktreeAnalyzedAfterTheLiveRootClaimsNothing(t *testing.T) {
	states := []domainmap.StampedScope{
		layer("/repo", 0, "/repo/a.go"),
		layer("/repo/.ukar/worktrees/CD-1", time.Hour, "/repo/.ukar/worktrees/CD-1/a.go"),
	}
	svc, _, _ := sourceService(states, "/repo")

	got, err := svc.RemovableOrphanFiles(context.Background(), "ws")
	if err != nil {
		t.Fatalf("RemovableOrphanFiles: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("a blocked worktree must claim nothing, got %v", sortedSet(got))
	}
}

func TestRemovableOrphanFiles_NothingWhenEveryLayerIsRegistered(t *testing.T) {
	states := []domainmap.StampedScope{layer("/repo", 0, "/repo/a.go"), layer("/repo/backend", 0, "/repo/backend/b.go")}
	svc, _, _ := sourceService(states, "/repo/backend")

	got, err := svc.RemovableOrphanFiles(context.Background(), "ws")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; the workspace directory and registered roots are never orphans", sortedSet(got), err)
	}
}

func TestRemovableOrphanFiles_LayersAreReadBeforeRoots(t *testing.T) {
	svc, _, calls := sourceService(nil, "/repo")
	if _, err := svc.RemovableOrphanFiles(context.Background(), "ws"); err != nil {
		t.Fatalf("RemovableOrphanFiles: %v", err)
	}
	if !reflect.DeepEqual(calls.order, []string{"stamps", "roots"}) {
		t.Fatalf("call order = %v; layers must be read first so a root added meanwhile only shrinks the answer", calls.order)
	}
}

// A workspace with no registered root and no directory would make every layer an orphan, and
// the index would skip every entity: the source must refuse rather than claim everything.
func TestRemovableOrphanFiles_NothingRegisteredRefusesInsteadOfClaimingEveryLayer(t *testing.T) {
	fx := newOrphanFixture(nil, nil, "") // no roots, empty directory
	svc := fx.service()
	svc.SetScopeStampReader(&stampReader{calls: fx.calls, states: []domainmap.StampedScope{
		layer("/repo", 0, "/repo/a.go"),
		layer("/repo/.ukar/worktrees/CD-1", 0, "/repo/.ukar/worktrees/CD-1/a.go"),
	}})

	got, err := svc.RemovableOrphanFiles(context.Background(), "ws")
	if !errors.Is(err, dmapp.ErrNoRegisteredRoot) || got != nil {
		t.Fatalf("got %v, %v; want ErrNoRegisteredRoot and no files", sortedSet(got), err)
	}
}

func TestRemovableOrphanFiles_UnwiredServiceFailsInsteadOfClaimingNothing(t *testing.T) {
	fx := newOrphanFixture(nil, []string{"/repo"}, "/repo")
	_, err := fx.service().RemovableOrphanFiles(context.Background(), "ws") // no stamp reader set
	if !errors.Is(err, dmapp.ErrOrphanScopeUnavailable) {
		t.Fatalf("err = %v, want ErrOrphanScopeUnavailable", err)
	}
}

func TestRemovableOrphanFiles_ReadFailuresPropagate(t *testing.T) {
	boom := errors.New("boom")

	svc, stamps, _ := sourceService(nil, "/repo")
	stamps.err = boom
	if _, err := svc.RemovableOrphanFiles(context.Background(), "ws"); !errors.Is(err, boom) {
		t.Fatalf("layer read error not propagated: %v", err)
	}

	fx := newOrphanFixture(nil, []string{"/repo"}, "/repo")
	fx.roots.err = boom
	svc2 := fx.service()
	svc2.SetScopeStampReader(&stampReader{calls: fx.calls})
	if _, err := svc2.RemovableOrphanFiles(context.Background(), "ws"); !errors.Is(err, boom) {
		t.Fatalf("root read error not propagated: %v", err)
	}
}
