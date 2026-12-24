package dmapp

import (
	"context"
	"errors"
	"testing"
)

func TestGitHistoryService_Annotate_NodeWithNoGit(t *testing.T) {
	svc := NewGitHistoryService(func(_ context.Context, _, _ string) ([]byte, error) {
		return nil, errors.New("exec: \"git\": executable file not found in $PATH")
	})
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got := svc.Annotate(context.Background(), "/repo", nodes, GitHistoryOptions{})
	if got[0].Git != nil {
		t.Errorf("want nil Git when git is unavailable, got %+v", got[0].Git)
	}
}

func TestGitHistoryService_Annotate_EmptyRepoRootLeavesGitNil(t *testing.T) {
	called := false
	svc := NewGitHistoryService(func(_ context.Context, _, _ string) ([]byte, error) {
		called = true
		return []byte("h1|| A|2026-01-01|msg\n"), nil
	})
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got := svc.Annotate(context.Background(), "", nodes, GitHistoryOptions{})
	if got[0].Git != nil {
		t.Errorf("want nil Git for empty repoRoot, got %+v", got[0].Git)
	}
	if called {
		t.Errorf("runner must not be invoked when repoRoot is empty")
	}
}

func TestGitHistoryService_Annotate_FewCommits(t *testing.T) {
	log := "aaa1111||Alice|2026-02-03|first commit\n" +
		"bbb2222|aaa1111|Bob|2026-02-04|second commit\n"
	svc := NewGitHistoryService(func(_ context.Context, repoRoot, pkgPath string) ([]byte, error) {
		if repoRoot != "/repo" || pkgPath != "internal/app/kanban" {
			t.Fatalf("unexpected args repoRoot=%q pkgPath=%q", repoRoot, pkgPath)
		}
		return []byte(log), nil
	})
	nodes := []GraphNode{{ID: "internal/app/kanban", Pkg: "internal/app/kanban"}}

	got := svc.Annotate(context.Background(), "/repo", nodes, GitHistoryOptions{})
	if got[0].Git == nil {
		t.Fatalf("want non-nil Git")
	}
	if len(got[0].Git.Commits) != 2 {
		t.Fatalf("want 2 commits, got %d: %+v", len(got[0].Git.Commits), got[0].Git.Commits)
	}
	if got[0].Git.Omitted != 0 {
		t.Errorf("want 0 omitted, got %d", got[0].Git.Omitted)
	}
	first := got[0].Git.Commits[0]
	if first.Hash != "aaa1111" || first.Author != "Alice" || first.Date != "2026-02-03" || first.Message != "first commit" {
		t.Errorf("unexpected first commit: %+v", first)
	}
	if len(first.Parents) != 0 {
		t.Errorf("want 0 parents for root commit, got %+v", first.Parents)
	}
}

func TestGitHistoryService_Annotate_CapTruncatesAndReportsOmitted(t *testing.T) {
	log := ""
	for i := 0; i < 40; i++ {
		log += "h|" + "|A|2026-01-01|msg\n"
	}
	svc := NewGitHistoryService(func(_ context.Context, _, _ string) ([]byte, error) {
		return []byte(log), nil
	})
	nodes := []GraphNode{{ID: "pkg", Pkg: "pkg"}}

	got := svc.Annotate(context.Background(), "/repo", nodes, GitHistoryOptions{MaxCommitsPerNode: 10})
	if len(got[0].Git.Commits) != 10 {
		t.Fatalf("want 10 commits (cap), got %d", len(got[0].Git.Commits))
	}
	if got[0].Git.Omitted != 30 {
		t.Errorf("want 30 omitted (40 - cap 10), got %d", got[0].Git.Omitted)
	}
}

func TestGitHistoryService_Annotate_MergeCommitHasMultipleParents(t *testing.T) {
	log := "mmm3333|aaa1111 bbb2222|Carol|2026-02-05|merge branch\n"
	svc := NewGitHistoryService(func(_ context.Context, _, _ string) ([]byte, error) {
		return []byte(log), nil
	})
	nodes := []GraphNode{{ID: "pkg", Pkg: "pkg"}}

	got := svc.Annotate(context.Background(), "/repo", nodes, GitHistoryOptions{})
	commits := got[0].Git.Commits
	if len(commits) != 1 {
		t.Fatalf("want 1 commit, got %d", len(commits))
	}
	if len(commits[0].Parents) != 2 || commits[0].Parents[0] != "aaa1111" || commits[0].Parents[1] != "bbb2222" {
		t.Errorf("want 2 parents [aaa1111 bbb2222], got %+v", commits[0].Parents)
	}
}

func TestGitHistoryService_Annotate_PathEscapingRepoRootIsRejected(t *testing.T) {
	called := false
	svc := NewGitHistoryService(func(_ context.Context, _, _ string) ([]byte, error) {
		called = true
		return []byte("h||A|2026-01-01|msg\n"), nil
	})
	nodes := []GraphNode{{ID: "escape", Pkg: "../../../etc"}}

	got := svc.Annotate(context.Background(), "/repo", nodes, GitHistoryOptions{})
	if got[0].Git != nil {
		t.Errorf("want nil Git for a path escaping repoRoot, got %+v", got[0].Git)
	}
	if called {
		t.Errorf("runner must not be invoked for a path that escapes repoRoot")
	}
}
