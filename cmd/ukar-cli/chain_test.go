package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// chainTestServer serves runbook.show from books and accepts runbook.run-record,
// appending each shown id to *shown so tests can assert traversal order.
func chainTestServer(t *testing.T, books map[string]runbook.Runbook, shown *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tools/runbook.show":
			var req struct {
				ID string `json:"id"`
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &req)
			rb, ok := books[req.ID]
			if !ok {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			*shown = append(*shown, req.ID)
			_ = json.NewEncoder(w).Encode(rb)
		case "/tools/runbook.run-record":
			_, _ = w.Write([]byte(`{"ack":true}`))
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
		}
	}))
}

func localStep(cmd string) runbook.Step {
	return runbook.Step{Command: cmd, Target: runbook.TargetLocal}
}

func runChainTest(t *testing.T, books map[string]runbook.Runbook, root string) ([]string, int) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // isolate ~/.ukar/runbook-runs log dirs
	var shown []string
	srv := chainTestServer(t, books, &shown)
	defer srv.Close()
	cli := newTestClient(srv.URL)
	cli.workspace = "WS"
	info := TUIInfo{Mode: ModePlain}
	code := runChain(context.Background(), cli, newStyler(info), info, root, runOpts{yes: true})
	return shown, code
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestRunChain_FollowsOnSuccess(t *testing.T) {
	books := map[string]runbook.Runbook{
		"root":  {ID: "root", Title: "root", Steps: []runbook.Step{localStep("true")}, Chain: []runbook.ChainLink{{RunbookID: "child", When: runbook.OnSuccess}}},
		"child": {ID: "child", Title: "child", Steps: []runbook.Step{localStep("true")}},
	}
	shown, code := runChainTest(t, books, "root")
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if len(shown) != 2 || shown[0] != "root" || shown[1] != "child" {
		t.Errorf("shown = %v, want [root child]", shown)
	}
}

func TestRunChain_OnFailureBranch(t *testing.T) {
	books := map[string]runbook.Runbook{
		"root": {ID: "root", Title: "root", Steps: []runbook.Step{localStep("false")}, Chain: []runbook.ChainLink{
			{RunbookID: "child", When: runbook.OnSuccess},
			{RunbookID: "recover", When: runbook.OnFailure},
		}},
		"child":   {ID: "child", Title: "child", Steps: []runbook.Step{localStep("true")}},
		"recover": {ID: "recover", Title: "recover", Steps: []runbook.Step{localStep("true")}},
	}
	shown, code := runChainTest(t, books, "root")
	if code != 1 {
		t.Errorf("exit = %d, want 1 (root failed)", code)
	}
	if !contains(shown, "recover") {
		t.Errorf("on_failure link must run recover; shown = %v", shown)
	}
	if contains(shown, "child") {
		t.Errorf("on_success link must NOT run after failure; shown = %v", shown)
	}
}

func TestRunChain_CycleGuard(t *testing.T) {
	books := map[string]runbook.Runbook{
		"a": {ID: "a", Title: "a", Steps: []runbook.Step{localStep("true")}, Chain: []runbook.ChainLink{{RunbookID: "b", When: runbook.Always}}},
		"b": {ID: "b", Title: "b", Steps: []runbook.Step{localStep("true")}, Chain: []runbook.ChainLink{{RunbookID: "a", When: runbook.Always}}},
	}
	shown, code := runChainTest(t, books, "a")
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if len(shown) != 2 {
		t.Errorf("cycle guard failed: each runbook must run once, shown = %v", shown)
	}
}

