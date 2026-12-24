package workspace

import (
	"context"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func TestGroupRootsResolver_ScratchRoots(t *testing.T) {
	ctx := context.Background()

	t.Run("scratch roots come last, after the group and the external paths", func(t *testing.T) {
		self := mustWS(t, "SELF", "/ws/self")
		if err := self.AddExternalPath("/var/ext", "registered"); err != nil {
			t.Fatal(err)
		}
		repo := &grFakeRepo{members: []*workspace.Workspace{self, mustWS(t, "COMP", "/ws/comp")}}
		roots, err := NewGroupRootsResolver(repo).WithScratchRoots([]string{"/tmp", "/private/tmp"}).RootsForWorkspace(ctx, "SELF")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"/ws/self", "/ws/comp", "/var/ext", "/tmp", "/private/tmp"}
		if !reflect.DeepEqual(roots, want) {
			t.Fatalf("want %v, got %v", want, roots)
		}
	})

	t.Run("the workspace folder stays the primary root for a relative path", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{mustWS(t, "SOLO", "/ws/solo")}}
		roots, err := NewGroupRootsResolver(repo).WithScratchRoots([]string{"/tmp"}).RootsForWorkspace(ctx, "SOLO")
		if err != nil {
			t.Fatal(err)
		}
		got, err := pathsafe.ConfineToGroup(roots, "notes/a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if got != "/ws/solo/notes/a.txt" {
			t.Errorf("a relative path must anchor to the workspace folder, got %q", got)
		}
		if _, err := pathsafe.ConfineToGroup(roots, "/tmp/claude-501/p/s/scratchpad/x.json"); err != nil {
			t.Errorf("a path in the scratch root must be accepted: %v", err)
		}
		if _, err := pathsafe.ConfineToGroup(roots, "/etc/passwd"); err == nil {
			t.Error("a path outside every root must still be refused")
		}
	})

	t.Run("no option keeps the answer as before", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{mustWS(t, "SOLO", "/ws/solo")}}
		roots, err := NewGroupRootsResolver(repo).RootsForWorkspace(ctx, "SOLO")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(roots, []string{"/ws/solo"}) {
			t.Fatalf("want only the workspace folder, got %v", roots)
		}
	})

	t.Run("the resolver keeps its own copy of the list", func(t *testing.T) {
		repo := &grFakeRepo{members: []*workspace.Workspace{mustWS(t, "SOLO", "/ws/solo")}}
		list := []string{"/tmp"}
		r := NewGroupRootsResolver(repo).WithScratchRoots(list)
		list[0] = "/changed"
		roots, err := r.RootsForWorkspace(ctx, "SOLO")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(roots, []string{"/ws/solo", "/tmp"}) {
			t.Fatalf("a later change of the caller list must not reach the resolver, got %v", roots)
		}
	})

	t.Run("an unknown workspace is still an error", func(t *testing.T) {
		repo := &grFakeRepo{members: nil}
		if _, err := NewGroupRootsResolver(repo).WithScratchRoots([]string{"/tmp"}).RootsForWorkspace(ctx, "X"); err == nil {
			t.Fatal("scratch roots must not hide a missing workspace")
		}
	})
}
