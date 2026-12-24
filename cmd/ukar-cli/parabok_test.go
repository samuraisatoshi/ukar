package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/parabok"
)

func TestExecuteParabokSync_DryRunAndLiveBridge(t *testing.T) {
	commit := "abc1234"
	exported := parabok.ExportPayload{
		SchemaVersion: 2,
		Repo:          "/tmp/repo",
		Campaigns:     []string{"perf"},
		Rejections: []parabok.ExportRejection{{
			Campaign:  "perf",
			Variant:   "0123456789abcdef0123456789abcdef",
			Claim:     "naive scan",
			Reason:    "too slow",
			CreatedAt: 100,
			Refs:      []parabok.RefTag{{Key: "card", Value: "CD-42"}},
		}},
		Spends: []parabok.ExportSpend{{
			Campaign:  "perf",
			ID:        7,
			Agent:     "claude",
			Tokens:    1500,
			Note:      "benchmark",
			CreatedAt: 101,
			Refs:      []parabok.RefTag{{Key: "card", Value: "CD-42"}, {Key: "epic", Value: "EP-07"}},
		}},
		Promotions: []parabok.ExportPromotion{{
			Campaign:  "perf",
			Variant:   "fedcba9876543210fedcba9876543210",
			Dest:      "/tmp/out",
			Kind:      "git",
			Phase:     "done",
			Status:    "on_frontier",
			Commit:    &commit,
			CreatedAt: 102,
			Refs:      []parabok.RefTag{{Key: "card", Value: "CD-42"}},
		}},
	}

	var mu sync.Mutex
	calls := make(map[string]map[string]any)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Ukar-Workspace") != "parabok-ws" {
			t.Errorf("unexpected workspace header: %q", r.Header.Get("X-Ukar-Workspace"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls[r.URL.Path] = body
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cli := &client{base: srv.URL, workspace: "parabok-ws", hc: srv.Client()}

	dry := executeParabokSync(context.Background(), cli, exported, true)
	if !dry.DryRun || len(dry.Planned) != 3 || len(calls) != 0 {
		t.Fatalf("unexpected dry run: %+v calls=%d", dry, len(calls))
	}

	live := executeParabokSync(context.Background(), cli, exported, false)
	if len(live.Errors) != 0 || live.Synced.Rejections != 1 || live.Synced.Spends != 1 || live.Synced.Promotions != 1 {
		t.Fatalf("unexpected live sync summary: %+v", live)
	}
	if calls["/tools/context.failed-attempt-record"]["card_id"] != "CD-42" {
		t.Fatalf("expected card_id CD-42 on failed-attempt-record: %+v", calls["/tools/context.failed-attempt-record"])
	}
	if calls["/tools/token.record"]["epic_id"] != "EP-07" {
		t.Fatalf("expected epic_id EP-07 on token.record: %+v", calls["/tools/token.record"])
	}
	if calls["/tools/context.note-add"]["category"] != "parabok_promotion" {
		t.Fatalf("expected parabok_promotion note: %+v", calls["/tools/context.note-add"])
	}
}

func TestParabokSync_EndToEndWithInstalledBinary(t *testing.T) {
	binPath, err := exec.LookPath("parabok")
	if envPath := os.Getenv(parabok.EnvBin); envPath != "" {
		binPath = envPath
		err = nil
	}
	if err != nil {
		t.Skip("parabok binary not installed")
	}
	bin, err := parabok.Locate(context.Background(), binPath, nil, parabok.MinVersion)
	if err != nil {
		t.Skipf("installed parabok does not satisfy %s: %v", parabok.MinVersion, err)
	}

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	work := filepath.Join(root, "work")
	dest := filepath.Join(root, "promoted")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) map[string]any {
		t.Helper()
		full := append([]string{"--repo", repo}, args...)
		out, err := exec.Command(bin.Path, full...).CombinedOutput()
		if err != nil {
			t.Fatalf("parabok %v failed: %v\n%s", args, err, out)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("parse %v output: %v\n%s", args, err, out)
		}
		return m
	}

	run("init")
	run("campaign", "create", "bench", "--metric", "ms:lower")
	v1 := run("seed", "--path", work, "--premise", "baseline", "--ref", "card=CD-99")["variant"].(string)
	run("score", "--variant", v1, "--key", "k1", "--metric", "ms=12")
	_ = os.WriteFile(filepath.Join(work, "a.txt"), []byte("v2"), 0o644)
	v2 := run("record", "--workspace", work, "--premise", "bad branch", "--ref", "card=CD-99")["variant"].(string)
	run("reject", "--variant", v2, "--reason", "regresses tail latency", "--ref", "card=CD-99")
	run("promote", "--variant", v1, "--dest", dest, "--ref", "card=CD-99")
	run("spend", "--tokens", "333", "--note", "profile", "--ref", "card=CD-99", "--ref", "epic=EP-02")

	exported, err := parabok.Export(context.Background(), bin.Path, repo, parabok.ExportOptions{Include: "all"})
	if err != nil {
		t.Fatalf("parabok.Export failed: %v", err)
	}
	actions := planParabokSync(exported)
	if len(actions) != 3 {
		t.Fatalf("expected 3 sync actions from real parabok 1.1.0 export, got %d: %+v", len(actions), actions)
	}
}
