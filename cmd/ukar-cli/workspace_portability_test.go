package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkspaceExportImportCLI(t *testing.T) {
	var lastPath string
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	cli := &client{base: srv.URL, hc: srv.Client()}
	sty := newStyler(TUIInfo{Mode: ModePlain})

	if code := runWorkspaceExport(context.Background(), cli, sty, []string{
		"--workspace", "ws-src", "--out", "/tmp/ws-src.tipiti", "--profile", "archival", "--recipient", "age1x",
	}); code != 0 {
		t.Fatalf("export exit=%d", code)
	}
	if lastPath != "/tools/workspace.export" || lastBody["profile"] != "archival" || lastBody["recipient"] != "age1x" {
		t.Fatalf("unexpected export call: path=%s body=%v", lastPath, lastBody)
	}

	if code := runWorkspaceImport(context.Background(), cli, sty, []string{
		"--archive", "/tmp/ws-src.tipiti", "--target-dir", "/tmp/ws-dst", "--target-workspace-id", "ws-dst", "--conflict", "rename",
	}); code != 0 {
		t.Fatalf("import exit=%d", code)
	}
	if lastPath != "/tools/workspace.import" || lastBody["target_workspace_id"] != "ws-dst" || lastBody["conflict_policy"] != "rename" {
		t.Fatalf("unexpected import call: path=%s body=%v", lastPath, lastBody)
	}

	if code := runWorkspaceExport(context.Background(), cli, sty, []string{}); code != 2 {
		t.Fatalf("expected exit=2 for missing export flags, got %d", code)
	}
	if code := runWorkspaceImport(context.Background(), cli, sty, []string{}); code != 2 {
		t.Fatalf("expected exit=2 for missing import flags, got %d", code)
	}
}
