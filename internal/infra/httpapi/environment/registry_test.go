package envhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// initRegistryTestRepo makes a real git checkout so resolveRepoRoot's
// worktreeinfra.ResolveRepoRoot validation (CD-WORKSPACE-GITROOT-FIELD)
// accepts it as Directory's legacy toplevel fallback.
func initRegistryTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")
	run("commit", "--allow-empty", "-q", "-m", "init")
	return dir
}

type fakeProbe struct{ live map[string]bool }

func (p fakeProbe) LiveEnvIDs(string) (map[string]bool, error) { return p.live, nil }

// fakeWS embeds the interface so only FindByID needs a body; the other methods are
// never called by RegistryHandlers.
type fakeWS struct {
	wsdomain.WorkspaceRepository
	dir string
}

func (f fakeWS) FindByID(context.Context, string) (*wsdomain.Workspace, error) {
	return &wsdomain.Workspace{Directory: f.dir}, nil
}

func do(t *testing.T, h *RegistryHandlers, route, body string) map[string]any {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, route, bytes.NewBufferString(body))
	req.Header.Set("X-Ukar-Workspace", "WS")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d body %s", route, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: decode: %v", route, err)
	}
	return out
}

func TestRegistryList_ReconcilesOrphanAndUntracked(t *testing.T) {
	repoDir := initRegistryTestRepo(t)

	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "gone", WorkspaceID: "WS"})
	reg.Record(envregistry.EnvRecord{EnvID: "live", WorkspaceID: "WS"})
	h := NewRegistryHandlers(reg, fakeProbe{live: map[string]bool{"live": true, "extra": true}}, fakeWS{dir: repoDir}, "")

	out := do(t, h, "/tools/environment.registry-list", `{}`)
	if out["reconciled"] != true {
		t.Fatalf("expected reconciled=true, got %v", out["reconciled"])
	}
	untracked, _ := out["untracked"].([]any)
	if len(untracked) != 1 || untracked[0] != "extra" {
		t.Errorf("expected untracked [extra], got %v", out["untracked"])
	}
	envs, _ := out["environments"].([]any)
	states := map[string]string{}
	for _, e := range envs {
		m := e.(map[string]any)
		states[m["env_id"].(string)] = m["state"].(string)
	}
	if states["gone"] != "orphan" {
		t.Errorf("missing runtime env must list as orphan, got %q", states["gone"])
	}
	if states["live"] != "active" {
		t.Errorf("live env must stay active, got %q", states["live"])
	}
}

func TestRegistryList_ScopedToWorkspace(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "mine", WorkspaceID: "WS"})
	reg.Record(envregistry.EnvRecord{EnvID: "other", WorkspaceID: "OTHER"})
	h := NewRegistryHandlers(reg, nil, nil, "")

	out := do(t, h, "/tools/environment.registry-list", `{"reconcile":false}`)
	envs, _ := out["environments"].([]any)
	if len(envs) != 1 || envs[0].(map[string]any)["env_id"] != "mine" {
		t.Errorf("list must be workspace-scoped by X-Ukar-Workspace, got %v", envs)
	}
}

func TestRegistryReleaseAndClaim(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "e1", WorkspaceID: "WS", Owner: "old"})
	h := NewRegistryHandlers(reg, nil, nil, "")

	claim := do(t, h, "/tools/environment.registry-claim", `{"env_id":"e1","owner":"new","owner_kind":"manual"}`)
	if claim["claimed"] != "e1" {
		t.Fatalf("claim failed: %v", claim)
	}
	if got := reg.List(envregistry.Filter{})[0].Owner; got != "new" {
		t.Errorf("claim must reassign owner, got %q", got)
	}

	rel := do(t, h, "/tools/environment.registry-release", `{"env_id":"e1"}`)
	if rel["released"] != "e1" {
		t.Fatalf("release failed: %v", rel)
	}
	if len(reg.List(envregistry.Filter{})) != 0 {
		t.Error("release must drop the row")
	}
}

func TestRegistryClaimUnknown404(t *testing.T) {
	h := NewRegistryHandlers(envregistry.New(nil), nil, nil, "")
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/environment.registry-claim", bytes.NewBufferString(`{"env_id":"ghost","owner":"x"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown claim must be 404, got %d", rec.Code)
	}
}
