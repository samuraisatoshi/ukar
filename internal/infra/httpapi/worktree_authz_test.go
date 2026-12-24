package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// newWorktreeTestServer builds an httptest.Server backed by a real
// WorktreeHandlers. bootWS is the boot-time workspace ID set via
// WithBootWorkspaceIDForTest (a test-only helper on WorktreeHandlers).
func newWorktreeTestServer(t *testing.T, bootWS string) *httptest.Server {
	t.Helper()
	h := wshttp.NewWorktreeHandlersWithBoot(nil, nil, bootWS)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func worktreePost(t *testing.T, srv *httptest.Server, body any, wsHeader string) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/tools/worktree.manage",
		bytes.NewReader(b))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST worktree.manage: %v", err)
	}
	return resp
}

// TestWorktreeManage_WorkspaceMismatch_403 verifies that a workspace_id in the
// body that diverges from X-Ukar-Workspace returns 403. Fix 3 — CD-703.
func TestWorktreeManage_WorkspaceMismatch_403(t *testing.T) {
	srv := newWorktreeTestServer(t, "ws-boot")
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "ws-evil", "action": "listActive"},
		"ws-boot") // header says ws-boot, body says ws-evil → mismatch
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("workspace mismatch: want 403, got %d", resp.StatusCode)
	}
}

// TestWorktreeManage_WorkspaceMatch_NotForbidden verifies that matching
// workspace_id does NOT return 403.
func TestWorktreeManage_WorkspaceMatch_NotForbidden(t *testing.T) {
	srv := newWorktreeTestServer(t, "ws-boot")
	defer srv.Close()

	// matching workspace_id == effective ws → no 403 (may 400 from git check)
	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "ws-boot", "action": "listActive"},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("matching workspace must NOT return 403; got %d", resp.StatusCode)
	}
}

// TestWorktreeManage_NoWorkspaceID_NotForbidden verifies that omitting
// workspace_id bypasses the mismatch guard entirely.
func TestWorktreeManage_NoWorkspaceID_NotForbidden(t *testing.T) {
	srv := newWorktreeTestServer(t, "ws-boot")
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"action": "listActive"}, // no workspace_id
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("no workspace_id: must not return 403; got %d", resp.StatusCode)
	}
}

// TestWorktreeManage_NoBootWS_NoBlock verifies that when no boot workspace is
// configured and no header is present, the guard is skipped.
func TestWorktreeManage_NoBootWS_NoBlock(t *testing.T) {
	srv := newWorktreeTestServer(t, "")
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "any-ws", "action": "listActive"},
		"") // no header, no boot
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Errorf("no boot ws: must not block; got 403")
	}
}

// ---------------------------------------------------------------------------
// resolveRepoRoot fail-loud regression (CD-WORKTREE-MANAGE-SILENT-REPO-FALLBACK)
//
// An explicit workspace_id or card_id that fails to resolve must return an
// error instead of silently falling back to defaultRepo — Provision/Release/
// PruneAll must never run against a different repository than the one
// explicitly requested.
// ---------------------------------------------------------------------------

// fakeCardTargetReader is a minimal CardTargetReader stub for these tests.
type fakeCardTargetReader struct {
	cards map[string]kanban.Card
}

func (f *fakeCardTargetReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, errors.New("card not found")
	}
	return c, nil
}

// newWorktreeTestServerWithRepo builds a WorktreeHandlers-backed test server
// with explicit wsRepo/cardReader, so resolveRepoRoot can be exercised beyond
// the always-nil setup in newWorktreeTestServer above.
func newWorktreeTestServerWithRepo(t *testing.T, bootWS string, wsRepo wsdomain.WorkspaceRepository, cardReader wshttp.CardTargetReader) *httptest.Server {
	t.Helper()
	h := wshttp.NewWorktreeHandlersWithBoot(wsRepo, cardReader, bootWS)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func TestWorktreeManage_UnknownWorkspaceID_404NotSilentFallback(t *testing.T) {
	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{}}
	srv := newWorktreeTestServerWithRepo(t, "ws-ghost", wsRepo, nil)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "ws-ghost", "action": "listActive"},
		"ws-ghost")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown workspace_id: want 404, got %d", resp.StatusCode)
	}
}

func TestWorktreeManage_NilWsRepo_ExplicitWorkspaceID_500NotSilentFallback(t *testing.T) {
	srv := newWorktreeTestServerWithRepo(t, "ws-boot", nil, nil)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "ws-boot", "action": "listActive"},
		"ws-boot")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("nil wsRepo + explicit workspace_id: want 500, got %d", resp.StatusCode)
	}
}

func TestWorktreeManage_CardTargetWorkspaceUnresolved_404NotSilentFallback(t *testing.T) {
	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{}}
	cardReader := &fakeCardTargetReader{cards: map[string]kanban.Card{
		"CD-GHOST": {TargetWorkspaceID: "ws-does-not-exist"},
	}}
	srv := newWorktreeTestServerWithRepo(t, "", wsRepo, cardReader)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"card_id": "CD-GHOST", "action": "listActive"},
		"")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("card target workspace unresolved: want 404, got %d", resp.StatusCode)
	}
}

func TestWorktreeManage_CardWithNoTargetWorkspace_ImplicitFallbackPreserved(t *testing.T) {
	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{}}
	cardReader := &fakeCardTargetReader{cards: map[string]kanban.Card{
		"CD-NOTARGET": {}, // TargetWorkspaceID left empty — not a resolution failure, just unset
	}}
	srv := newWorktreeTestServerWithRepo(t, "", wsRepo, cardReader)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"card_id": "CD-NOTARGET", "action": "listActive"},
		"")
	defer resp.Body.Close()
	// No target workspace bound on the card is not a resolution failure — must
	// still fall back to defaultRepo (may 500 from an unrelated git check in
	// this test's temp dir, but never the resolution-error paths above).
	if resp.StatusCode == http.StatusNotFound {
		t.Errorf("card with no target workspace: must not 404 (that's the fail-loud path for unresolved hints); got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK regression
//
// An absolute WORKTREE_BASE_PATH (this process's own override) must never be
// applied to a repoRoot resolved to a foreign workspace — the provisioned
// worktree must land under THAT workspace's own repo, not under this
// process's fixed absolute directory.
// ---------------------------------------------------------------------------

func TestWorktreeManage_Provision_ForeignWorkspace_IgnoresAbsoluteBaseDirOverride(t *testing.T) {
	foreignRepo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", foreignRepo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	runGit("commit", "--allow-empty", "-q", "-m", "init")

	// Simulate this process's own absolute WORKTREE_BASE_PATH override,
	// scoped to a directory that has nothing to do with the foreign repo.
	ownAbsoluteOverride := t.TempDir()
	t.Setenv("WORKTREE_BASE_PATH", ownAbsoluteOverride)

	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{
		"WS-FOREIGN": {ID: wsdomain.MustWorkspaceID("WS-FOREIGN"), Directory: foreignRepo},
	}}
	srv := newWorktreeTestServerWithRepo(t, "WS-FOREIGN", wsRepo, nil)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "WS-FOREIGN", "action": "provision", "card_id": "CD-BASEDIR-LEAK-TEST"},
		"WS-FOREIGN")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("provision: want 200, got %d: %s", resp.StatusCode, body)
	}
	var result struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(result.Path, foreignRepo) {
		t.Errorf("provisioned path %q must be under the foreign repo %q, not the process's own WORKTREE_BASE_PATH override %q",
			result.Path, foreignRepo, ownAbsoluteOverride)
	}
	if strings.HasPrefix(result.Path, ownAbsoluteOverride) {
		t.Errorf("provisioned path %q leaked into this process's own absolute override %q — CD-WORKTREE-BASEDIR-CROSS-WORKSPACE-LEAK regression",
			result.Path, ownAbsoluteOverride)
	}
}

// ---------------------------------------------------------------------------
// CD-WORKSPACE-GITROOT-FIELD regression
// ---------------------------------------------------------------------------

// TestWorktreeManage_GitRootSet_UsedOverDirectory: a workspace with GitRoot
// registered separately from Directory (Directory a parent folder with
// sibling checkouts) must resolve to GitRoot, not Directory.
func TestWorktreeManage_GitRootSet_UsedOverDirectory(t *testing.T) {
	directory := t.TempDir()
	gitRoot := directory + "/checkout"
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", gitRoot}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(gitRoot, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	runGit("commit", "--allow-empty", "-q", "-m", "init")

	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{
		"WS-GITROOT": {ID: wsdomain.MustWorkspaceID("WS-GITROOT"), Directory: directory, GitRoot: gitRoot},
	}}
	srv := newWorktreeTestServerWithRepo(t, "WS-GITROOT", wsRepo, nil)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "WS-GITROOT", "action": "provision", "card_id": "CD-GITROOT-TEST"},
		"WS-GITROOT")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("provision: want 200, got %d: %s", resp.StatusCode, body)
	}
	var result struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(result.Path, gitRoot) {
		t.Errorf("provisioned path %q must be under GitRoot %q (not Directory %q)", result.Path, gitRoot, directory)
	}
}

// TestWorktreeManage_DirectoryNotToplevel_NoGitRoot_FailsExplicit reproduces
// the ancestor-repo-mismatch registration (Directory is a parent folder
// containing sibling checkouts, no GitRoot registered) over real HTTP — must
// fail loud (500) instead of silently resolving into an unrelated ancestor
// repo (the original CD-WORKTREE-ANCESTOR-REPO-MISMATCH incident).
func TestWorktreeManage_DirectoryNotToplevel_NoGitRoot_FailsExplicit(t *testing.T) {
	ancestor := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", ancestor}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "test")
	runGit("commit", "--allow-empty", "-q", "-m", "init")
	directory := ancestor + "/container"
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	wsRepo := &fakeDispatchWsRepo{workspaces: map[string]*wsdomain.Workspace{
		"WS-NOTTOPLEVEL": {ID: wsdomain.MustWorkspaceID("WS-NOTTOPLEVEL"), Directory: directory},
	}}
	srv := newWorktreeTestServerWithRepo(t, "WS-NOTTOPLEVEL", wsRepo, nil)
	defer srv.Close()

	resp := worktreePost(t, srv,
		map[string]interface{}{"workspace_id": "WS-NOTTOPLEVEL", "action": "listActive"},
		"WS-NOTTOPLEVEL")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		body, _ := io.ReadAll(resp.Body)
		t.Errorf("want 500 (fail loud, never silently resolve into the ancestor repo), got %d: %s", resp.StatusCode, body)
	}
}
