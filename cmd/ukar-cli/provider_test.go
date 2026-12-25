package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderCLI_ListConfigureTestRevoke(t *testing.T) {
	var lastMethod, lastPath, lastKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastPath = r.URL.Path
		switch r.URL.Path {
		case "/tools/provider.list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"providers": []map[string]any{{"id": "native", "state": "native"}},
				"routing":   map[string]any{"workspace_id": "ukar", "default_factory": "native"},
			})
		case "/tools/provider.configure":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastKey, _ = body["api_key"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "key_masked": "***"})
		case "/tools/provider.test":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "provider": map[string]any{"id": "grok", "state": "ready_api_key"}})
		case "/tools/provider.revoke":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "revoked": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := &client{base: srv.URL, workspace: "ukar", hc: srv.Client()}
	if rc := runProviderList(context.Background(), cli); rc != 0 || lastMethod != http.MethodGet {
		t.Fatalf("list failed rc=%d method=%s path=%s", rc, lastMethod, lastPath)
	}
	if rc := runProviderConfigure(context.Background(), cli, []string{"--factory=grok", "--default-factory=native", "--reviewer-factory=grok"}); rc != 0 {
		t.Fatalf("configure failed rc=%d", rc)
	}
	if rc := runProviderTest(context.Background(), cli, []string{"--factory=grok"}); rc != 0 {
		t.Fatalf("test failed rc=%d", rc)
	}
	if rc := runProviderRevoke(context.Background(), cli, []string{"--factory=grok"}); rc != 0 {
		t.Fatalf("revoke failed rc=%d", rc)
	}
	secret, err := readSecretFromReader(strings.NewReader("xai-test-secret\n"))
	if err != nil || secret != "xai-test-secret" {
		t.Fatalf("readSecretFromReader got %q err=%v", secret, err)
	}
	_ = lastKey
}
