package opencodeserve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Runs the whole client against an isolated, real `opencode serve` with no model
// call. The isolated server has no provider, so the prompt fails at once with
// provider.no-route; that exercises create, prompt, active list, session, message
// and delete end to end at no token cost. Setup facts: the contract record in
// obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md.
func TestRealServer_NoProviderRun_FailsWithoutModelCall(t *testing.T) {
	if testing.Short() {
		t.Skip("real opencode server test skipped in -short mode")
	}
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skipf("opencode is not installed (%v): the real-server test cannot run", err)
	}
	version, err := readServerVersion(context.Background(), bin)
	if err != nil {
		t.Skipf("opencode version unreadable (%v): the real-server test cannot run", err)
	}
	if !strings.Contains(version, "v2.3.") {
		t.Skipf("installed %q; this contract was measured on opencode v2.3.x: real-server test skipped", version)
	}

	base := t.TempDir()
	for env, dir := range map[string]string{"XDG_CONFIG_HOME": "cfg", "XDG_DATA_HOME": "data", "XDG_STATE_HOME": "state", "XDG_CACHE_HOME": "cache"} {
		p := filepath.Join(base, dir)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(env, p)
	}
	proj := filepath.Join(base, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	sup := NewSupervisor(bin, proj)
	port, password, err := sup.StartServer(ctx, "real-run")
	if err != nil {
		t.Fatalf("StartServer on %s: %v", version, err)
	}
	defer func() { _ = sup.StopServer("real-run") }()

	c := NewClient(port, password, version)
	// A provider that no catalog has: ollama/llama3.2 now routes to a local Ollama.
	sessionID, err := c.CreateSession(ctx, CreateSessionRequest{Directory: proj, ProviderID: "ukar-no-route", ModelID: "none"})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	receipt, err := c.SendPrompt(ctx, sessionID, "ping")
	if err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	res, err := c.AwaitFinished(ctx, sessionID, receipt.CreatedMs, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("AwaitFinished: %v", err)
	}
	if res.Outcome != "failed" || res.ErrType == "" {
		t.Fatalf("result = %+v, want outcome failed with an error type (no provider in the isolated server)", res)
	}
	t.Logf("%s: run ended %s, error %s: %s", version, res.Outcome, res.ErrType, res.ErrMessage)

	active, err := c.ActiveSessions(ctx)
	if err != nil || len(active) != 0 {
		t.Fatalf("active sessions after the run = %v, %v; want none", active, err)
	}
	for i := 1; i <= 2; i++ {
		if err := c.DeleteSession(ctx, sessionID); err != nil {
			t.Fatalf("DeleteSession #%d: %v", i, err)
		}
	}
}
