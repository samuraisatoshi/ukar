package workspace

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
)

// fakeResolverRepo is a minimal in-memory WorkspaceRepository double for
// ResolveWithScoring tests. FindByDirectoryPrefix mirrors the fixed SQL
// contract (longest-prefix match, archived excluded) so these tests exercise
// the resolver's own logic independently of the Postgres query, which is
// covered by the integration test in internal/infra/postgres.
type fakeResolverRepo struct {
	all []*Workspace
}

func (r *fakeResolverRepo) FindByID(_ context.Context, id string) (*Workspace, error) {
	for _, w := range r.all {
		if w.ID.String() == id {
			return w, nil
		}
	}
	return nil, errors.New("not found")
}

func (r *fakeResolverRepo) FindByDirectory(_ context.Context, dir string) (*Workspace, error) {
	for _, w := range r.all {
		if w.Directory == dir {
			return w, nil
		}
	}
	return nil, errors.New("not found")
}

func (r *fakeResolverRepo) List(_ context.Context, status string) ([]*Workspace, error) {
	if status == "" {
		return r.all, nil
	}
	var out []*Workspace
	for _, w := range r.all {
		if string(w.Status) == status {
			out = append(out, w)
		}
	}
	return out, nil
}

func (r *fakeResolverRepo) Save(_ context.Context, _ *Workspace) error { return nil }
func (r *fakeResolverRepo) Delete(_ context.Context, _ string) error   { return nil }
func (r *fakeResolverRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (r *fakeResolverRepo) Search(_ context.Context, _ string) ([]*Workspace, error) { return nil, nil }
func (r *fakeResolverRepo) FindGroupMembers(_ context.Context, _ string) ([]*Workspace, error) {
	return nil, nil
}

// FindByDirectoryPrefix mirrors the fixed pg_workspace_repo.go contract: the
// longest directory-prefix match among NON-archived workspaces only.
func (r *fakeResolverRepo) FindByDirectoryPrefix(_ context.Context, absPath string) (*Workspace, error) {
	var best *Workspace
	bestLen := -1
	for _, w := range r.all {
		if w.Status == StatusArchived || w.Directory == "" {
			continue
		}
		if strings.HasPrefix(absPath, w.Directory) && len(w.Directory) > bestLen {
			best = w
			bestLen = len(w.Directory)
		}
	}
	return best, nil
}

func newTestWorkspace(id, dir string, status WorkspaceStatus) *Workspace {
	return &Workspace{ID: MustWorkspaceID(id), Name: id, Directory: dir, Status: status}
}

// TestResolveWithScoring_ArchivedDoesNotWinOverActiveAncestor reproduces the
// real bug reported via A2A (Q002-workspace-gate-binding, session
// UKAR-CLI-V3-T10): an archived workspace registered with a deeper/more
// specific Directory must never outrank an active ancestor workspace whose
// Directory is a shorter prefix of the same path — even when the archived
// one is, by directory length alone, "more specific".
func TestResolveWithScoring_ArchivedDoesNotWinOverActiveAncestor(t *testing.T) {
	archivedCore := newTestWorkspace("UKAR-CLI-CORE", "/Users/alice/CursorProjects/Ukar/ukar", StatusArchived)
	activeV3 := newTestWorkspace("UKAR-CLI-V3", "/Users/alice/CursorProjects/Ukar", StatusActive)
	repo := &fakeResolverRepo{all: []*Workspace{archivedCore, activeV3}}
	resolver := NewWorkspaceResolver(repo)

	path := "/Users/alice/CursorProjects/Ukar/ukar/.ukar/worktrees/UKARCLI-V3-047-T06/adapters/howrun/process_lifecycle_test.go"
	hints := ResolveHints{CardWorkspaceID: "UKAR-CLI-V3"}

	res, err := resolver.ResolveWithScoring(context.Background(), path, hints)
	if err != nil {
		t.Fatalf("ResolveWithScoring: %v", err)
	}
	if res.Ambiguous {
		t.Fatalf("expected a direct resolution, got Ambiguous with candidates: %+v", res.Candidates)
	}
	if res.Resolved == nil {
		t.Fatal("expected Resolved to be set")
	}
	if got := res.Resolved.ID.String(); got != "UKAR-CLI-V3" {
		t.Errorf("Resolved = %q, want %q (archived UKAR-CLI-CORE must not win despite deeper Directory)", got, "UKAR-CLI-V3")
	}
}

// TestResolveWithScoring_ArchivedOnlyMatch_SurfacesAsVisibleCandidate covers
// the case with no active ancestor at all: the resolver must never silently
// auto-resolve to the archived workspace, but it also must not hide the
// match entirely — it surfaces as a visible, unscored candidate so the
// caller (or a human) can decide.
func TestResolveWithScoring_ArchivedOnlyMatch_SurfacesAsVisibleCandidate(t *testing.T) {
	archivedOnly := newTestWorkspace("WS-ARCHIVED-ONLY", "/srv/archived-project", StatusArchived)
	unrelatedActive := newTestWorkspace("WS-OTHER", "/srv/other-project", StatusActive)
	repo := &fakeResolverRepo{all: []*Workspace{archivedOnly, unrelatedActive}}
	resolver := NewWorkspaceResolver(repo)

	path := "/srv/archived-project/deep/file.go"
	res, err := resolver.ResolveWithScoring(context.Background(), path, ResolveHints{})
	if err != nil {
		t.Fatalf("ResolveWithScoring: %v", err)
	}
	if !res.Ambiguous {
		t.Fatalf("expected Ambiguous=true (never a silent Resolved for an archived-only match), got Resolved=%v", res.Resolved)
	}
	if res.Resolved != nil {
		t.Errorf("Resolved must stay nil for an archived-only match, got %q", res.Resolved.ID.String())
	}
	if len(res.Candidates) != 1 {
		t.Fatalf("expected exactly 1 visible candidate, got %d: %+v", len(res.Candidates), res.Candidates)
	}
	cand := res.Candidates[0]
	if cand.Workspace.ID.String() != "WS-ARCHIVED-ONLY" {
		t.Errorf("candidate workspace = %q, want %q", cand.Workspace.ID.String(), "WS-ARCHIVED-ONLY")
	}
	found := false
	for _, s := range cand.Signals {
		if s == "archived-directory-match" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected signal %q on the archived candidate, got %v", "archived-directory-match", cand.Signals)
	}
}

// TestFindArchivedDirectoryMatch_CaseInsensitiveOnNonLinux reproduces
// CD-UKAR-WS-ID-NORMALIZATION: macOS/Windows filesystems are case-insensitive,
// so a session's actual cwd casing ("/srv/Archived-Project") can differ from
// the Directory stored at registration time ("/srv/archived-project") while
// still being the SAME directory. On Linux this must stay exact, since two
// genuinely different directories could differ only by case there.
func TestFindArchivedDirectoryMatch_CaseInsensitiveOnNonLinux(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("directory casing is significant on Linux — this scenario does not apply")
	}
	archivedOnly := newTestWorkspace("WS-ARCHIVED-CASE", "/srv/archived-project", StatusArchived)
	repo := &fakeResolverRepo{all: []*Workspace{archivedOnly}}
	resolver := NewWorkspaceResolver(repo)

	path := "/srv/Archived-Project/deep/file.go"
	res, err := resolver.ResolveWithScoring(context.Background(), path, ResolveHints{})
	if err != nil {
		t.Fatalf("ResolveWithScoring: %v", err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].Workspace.ID.String() != "WS-ARCHIVED-CASE" {
		t.Fatalf("expected the archived workspace to surface despite differing cwd casing, got %+v", res.Candidates)
	}
}
