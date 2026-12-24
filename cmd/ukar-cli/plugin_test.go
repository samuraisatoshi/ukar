package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

func TestVerifyRepoMatchesWorkspace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path string `json:"path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Path == "/repo/client-a" {
			_ = json.NewEncoder(w).Encode(map[string]any{"workspace": map[string]string{"ID": "client-a"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"workspace": nil})
	}))
	defer srv.Close()

	cli := &client{base: srv.URL, hc: srv.Client()}

	if err := verifyRepoMatchesWorkspace(context.Background(), cli, "", "/repo/client-a"); err == nil {
		t.Fatal("expected error when workspace is empty")
	}
	if err := verifyRepoMatchesWorkspace(context.Background(), cli, "client-b", "/repo/client-a"); err == nil || !strings.Contains(err.Error(), "cross-workspace isolation") {
		t.Fatalf("expected cross-workspace isolation error, got %v", err)
	}
	if err := verifyRepoMatchesWorkspace(context.Background(), cli, "client-a", "/repo/unknown"); err == nil {
		t.Fatal("expected error for unregistered repo")
	}
	if err := verifyRepoMatchesWorkspace(context.Background(), cli, "CLIENT-A", "/repo/client-a"); err != nil {
		t.Fatalf("expected case-insensitive match to pass, got %v", err)
	}
}

func TestExecutePluginSync_IdempotentAndDryRun(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, strings.TrimPrefix(r.URL.Path, "/tools/"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cli := &client{base: srv.URL, workspace: "client-a", hc: srv.Client()}
	statePath := filepath.Join(t.TempDir(), ".ukar", "plugin-sync-state.json")
	commit := "abc123"
	payload := extplugin.ExportPayload{
		SchemaVersion: 2,
		Repo:          "/repo/client-a",
		Campaigns:     []string{"perf"},
		Rejections: []extplugin.ExportRejection{
			{Campaign: "perf", Variant: "var-rej-1", Claim: "c", Reason: "slow", Refs: []extplugin.RefTag{{Key: "card", Value: "CD-1"}}},
		},
		Spends: []extplugin.ExportSpend{
			{Campaign: "perf", ID: 7, Agent: "worker", Tokens: 420, Note: "bench", Refs: []extplugin.RefTag{{Key: "card", Value: "CD-1"}, {Key: "epic", Value: "EP-1"}}},
		},
		Promotions: []extplugin.ExportPromotion{
			{Campaign: "perf", Variant: "var-win-1", Dest: "/repo/client-a", Kind: "git", Phase: "done", Commit: &commit},
			{Campaign: "perf", Variant: "var-wip-2", Dest: "/repo/client-a", Kind: "git", Phase: "pending"},
		},
	}

	// Dry run plans 3 actions without calling ukar-core or writing state file.
	dry, err := executePluginSync(context.Background(), "parabok", cli, payload, statePath, true)
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if len(dry.Planned) != 3 || len(calls) != 0 {
		t.Fatalf("dry-run unexpected: planned=%d calls=%d", len(dry.Planned), len(calls))
	}
	if _, err := os.Stat(statePath); err == nil {
		t.Fatal("dry-run must not write state file")
	}

	// First live run dispatches 3 actions and records keys.
	first, err := executePluginSync(context.Background(), "parabok", cli, payload, statePath, false)
	if err != nil || len(first.Errors) != 0 {
		t.Fatalf("first sync failed: %+v err=%v", first, err)
	}
	if first.Synced.Rejections != 1 || first.Synced.Spends != 1 || first.Synced.Promotions != 1 {
		t.Fatalf("first sync counts wrong: %+v", first.Synced)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 3 calls on first run, got %d", len(calls))
	}

	// Second live run deduplicates all 3 actions idempotently.
	second, err := executePluginSync(context.Background(), "parabok", cli, payload, statePath, false)
	if err != nil || len(second.Errors) != 0 {
		t.Fatalf("second sync failed: %+v err=%v", second, err)
	}
	if second.Skipped.Rejections != 1 || second.Skipped.Spends != 1 || second.Skipped.Promotions != 1 {
		t.Fatalf("second sync skipped counts wrong: %+v", second.Skipped)
	}
	if len(calls) != 3 {
		t.Fatalf("expected 0 extra calls on second run, got total %d", len(calls))
	}
}

func TestRunPluginSync_RefusesMissingExplicitWorkspaceEvenWithEnv(t *testing.T) {
	t.Setenv("UKAR_WORKSPACE_ID", "SHOULD-NOT-BE-USED")
	descs := []extplugin.PluginDescriptor{{Name: "sample", Binary: "sample", MinVersion: "1.0.0"}}
	code := runPluginSync(context.Background(), nil, descs, "config/external-plugins.yaml", []string{"--plugin", "sample"})
	if code != 2 {
		t.Fatalf("expected exit code 2 without explicit --workspace, got %d", code)
	}
}
