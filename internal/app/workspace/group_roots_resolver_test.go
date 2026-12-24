package workspace

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// grFakeRepo is a minimal WorkspaceRepository whose FindGroupMembers is scripted;
// the rest are no-ops (GroupRootsResolver only calls FindGroupMembers).
type grFakeRepo struct {
	members []*workspace.Workspace
	err     error
}

func (f *grFakeRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return f.members, f.err
}
func (f *grFakeRepo) FindByID(context.Context, string) (*workspace.Workspace, error) { return nil, nil }
func (f *grFakeRepo) FindByDirectory(context.Context, string) (*workspace.Workspace, error) {
	return nil, nil
}
func (f *grFakeRepo) List(context.Context, string) ([]*workspace.Workspace, error) { return nil, nil }
func (f *grFakeRepo) Save(context.Context, *workspace.Workspace) error             { return nil }
func (f *grFakeRepo) Delete(context.Context, string) error                         { return nil }
func (f *grFakeRepo) DeleteChecked(context.Context, string, bool) (map[string]int, error) {
	return nil, nil
}
func (f *grFakeRepo) FindByDirectoryPrefix(context.Context, string) (*workspace.Workspace, error) {
	return nil, nil
}
func (f *grFakeRepo) Search(context.Context, string) ([]*workspace.Workspace, error) { return nil, nil }

func mustWS(t *testing.T, id, dir string) *workspace.Workspace {
	t.Helper()
	w, err := workspace.NewWorkspace(id, id, dirOrPlaceholder(dir))
	if err != nil {
		t.Fatalf("NewWorkspace(%s): %v", id, err)
	}
	w.Directory = dir // allow empty Directory for the no-directory cases
	return w
}

// NewWorkspace rejects an empty dir, so build with a placeholder then override.
func dirOrPlaceholder(dir string) string {
	if dir == "" {
		return "/placeholder"
	}
	return dir
}

func TestGroupRootsResolver_RootsForWorkspace(t *testing.T) {
	ctx := context.Background()

	t.Run("standalone yields single root", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{mustWS(t, "SOLO", "/ws/solo")}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "SOLO")
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) != 1 || roots[0] != "/ws/solo" {
			t.Errorf("want [/ws/solo], got %v", roots)
		}
	})

	t.Run("request workspace directory is first", func(t *testing.T) {
		// FindGroupMembers returns orchestrator-first; the resolver must reorder so
		// the REQUEST workspace (a component) anchors relative paths.
		repo := &grFakeRepo{members: []*workspace.Workspace{
			mustWS(t, "ORCH", "/ws/orch"),
			mustWS(t, "COMP1", "/ws/c1"),
			mustWS(t, "COMP2", "/ws/c2"),
		}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "COMP1")
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) != 3 || roots[0] != "/ws/c1" {
			t.Fatalf("request root must be first; got %v", roots)
		}
		got := map[string]bool{roots[0]: true, roots[1]: true, roots[2]: true}
		for _, want := range []string{"/ws/orch", "/ws/c1", "/ws/c2"} {
			if !got[want] {
				t.Errorf("missing root %s in %v", want, roots)
			}
		}
	})

	t.Run("member without directory is skipped", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{
			mustWS(t, "ORCH", "/ws/orch"),
			mustWS(t, "GHOST", ""), // no directory → skipped
		}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "ORCH")
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) != 1 || roots[0] != "/ws/orch" {
			t.Errorf("want [/ws/orch], got %v", roots)
		}
	})

	t.Run("request workspace without directory errors", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{
			mustWS(t, "SELF", ""),
			mustWS(t, "OTHER", "/ws/o"),
		}}
		if _, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "SELF"); err == nil {
			t.Error("expected error when the request workspace has no directory")
		}
	})

	t.Run("repo error is propagated", func(t *testing.T) {
		repo := &grFakeRepo{err: errors.New("boom")}
		if _, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "X"); err == nil {
			t.Error("expected propagated repo error")
		}
	})

	t.Run("empty workspace id errors", func(t *testing.T) {
		if _, err := NewGroupRootsResolver(&grFakeRepo{}).RootsForWorkspace(ctx, ""); err == nil {
			t.Error("expected error for empty workspace id")
		}
	})

	t.Run("approved external path is appended and accepted by pathsafe, unregistered paths still rejected", func(t *testing.T) {

		self := mustWS(t, "SELF2", "/ws/self2")
		if err := self.AddExternalPath("/tmp/ukar-logs", "bash output logs"); err != nil {
			t.Fatalf("AddExternalPath: %v", err)
		}
		repo := &grFakeRepo{members: []*workspace.Workspace{self}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "SELF2")
		if err != nil {
			t.Fatal(err)
		}
		if len(roots) != 2 {
			t.Fatalf("want 2 roots (workspace dir + external path), got %v", roots)
		}

		if _, err := pathsafe.ConfineToGroup(roots, "/tmp/ukar-logs/run-1793.log"); err != nil {
			t.Errorf("registered external path must be accepted: %v", err)
		}
		if _, err := pathsafe.ConfineToGroup(roots, "/tmp/some-other-dir/file.log"); err == nil {
			t.Error("unregistered external path must still be rejected")
		}
	})

	t.Run("external path on a sibling component does not leak to the requester", func(t *testing.T) {
		sibling := mustWS(t, "SIBLING", "/ws/sibling")
		_ = sibling.AddExternalPath("/tmp/sibling-only", "sibling's own logs")
		requester := mustWS(t, "REQUESTER", "/ws/requester")
		repo := &grFakeRepo{members: []*workspace.Workspace{requester, sibling}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "REQUESTER")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pathsafe.ConfineToGroup(roots, "/tmp/sibling-only/file.log"); err == nil {
			t.Error("a sibling's external path must not be usable by the requester")
		}
	})
}
