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

func validateSyncRequest(r *http.Request, tool string) (int, string) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return http.StatusBadRequest, "invalid json"
	}
	str := func(k string) string {
		v, _ := body[k].(string)
		return strings.TrimSpace(v)
	}
	switch tool {
	case "context.failed-attempt-record":
		if str("workspace_id") == "" || str("approach") == "" || str("error_summary") == "" {
			return http.StatusBadRequest, "workspace_id, approach, and error_summary are required"
		}
		if _, hasOld := body["error"]; hasOld {
			return http.StatusBadRequest, "unexpected legacy key error"
		}
	case "token.record":
		if str("agentId") == "" || str("model") == "" || str("requestId") == "" || str("operation") == "" {
			return http.StatusBadRequest, "agentId, model, requestId, and operation are required"
		}
		if _, ok := body["inputTokens"].(float64); !ok {
			return http.StatusBadRequest, "inputTokens must be numeric"
		}
		if _, ok := body["outputTokens"].(float64); !ok {
			return http.StatusBadRequest, "outputTokens must be numeric"
		}
		if _, hasOld := body["agent_id"]; hasOld {
			return http.StatusBadRequest, "unexpected snake_case agent_id"
		}
		if str("cardId") != "CD-1" || str("sprintId") != "SP-1" {
			return http.StatusBadRequest, "cardId and sprintId must be forwarded"
		}
	case "context.note-add":
		if str("workspaceId") == "" || str("content") == "" {
			return http.StatusBadRequest, "workspaceId and content are required"
		}
		if str("type") != "decision" {
			return http.StatusBadRequest, "type must be decision"
		}
		if _, ok := body["tags"].([]any); !ok {
			return http.StatusBadRequest, "tags must be an array"
		}
		if _, hasOld := body["note"]; hasOld {
			return http.StatusBadRequest, "unexpected legacy key note"
		}
	default:
		return http.StatusNotFound, "unknown tool " + tool
	}
	return http.StatusOK, ""
}

func TestExecutePluginSync_IdempotentAndDryRun(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tool := strings.TrimPrefix(r.URL.Path, "/tools/")
		if status, msg := validateSyncRequest(r, tool); status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
			return
		}
		mu.Lock()
		calls = append(calls, tool)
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
			{Campaign: "perf", ID: 7, Agent: "worker", Tokens: 420, Note: "bench", Refs: []extplugin.RefTag{{Key: "card", Value: "CD-1"}, {Key: "sprint", Value: "SP-1"}}},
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

	// First live run dispatches 3 actions and records keys atomically.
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
	if _, err := os.Stat(statePath + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp state file must be renamed away after save")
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

func TestFlagStrOpt_EqualsAndSeparate(t *testing.T) {
	args := []string{"--plugin=sample", "--workspace=client-a", "--repo", "/tmp/r"}
	if got := flagStrOpt(args, "--plugin", ""); got != "sample" {
		t.Fatalf("plugin=%q, want sample", got)
	}
	if got := flagStrOpt(args, "--workspace", ""); got != "client-a" {
		t.Fatalf("workspace=%q, want client-a", got)
	}
	if got := flagStrOpt(args, "--repo", ""); got != "/tmp/r" {
		t.Fatalf("repo=%q, want /tmp/r", got)
	}
	if got := flagStrOpt(args, "--missing", "def"); got != "def" {
		t.Fatalf("missing=%q, want def", got)
	}
}

func TestRunPluginSync_AcceptsEqualsWorkspaceFlag(t *testing.T) {
	repoDir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"workspace":{"ID":"client-b"}}`))
	}))
	defer srv.Close()
	t.Setenv("UKAR_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	descs := []extplugin.PluginDescriptor{{Name: "sample", Binary: "sample", MinVersion: "1.0.0"}}
	// Proves --workspace=client-a is parsed and hits workspace isolation (not missing-flag error).
	code := runPluginSync(context.Background(), nil, descs, "config/external-plugins.yaml", []string{"--plugin=sample", "--workspace=client-a", "--repo=" + repoDir})
	if code != 2 {
		t.Fatalf("expected exit code 2 on workspace mismatch, got %d", code)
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
