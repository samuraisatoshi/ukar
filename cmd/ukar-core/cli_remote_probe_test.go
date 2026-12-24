package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

type stubProbeValidator struct {
	key    string
	claims rbac.APIKeyClaims
}

func (v stubProbeValidator) Validate(_ context.Context, raw string) (rbac.APIKeyClaims, error) {
	if raw == v.key {
		return v.claims, nil
	}
	return rbac.APIKeyClaims{}, errors.New("invalid api key")
}

func TestRemoteProbeHappyPathAndErrors(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	const secret = "ukar_live_probe_secret_987654321"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v1.5.0"})
	})
	srv := mcphttp.NewServer(cat, apppolicy.NewService(apppolicy.Options{}), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	srv.Register(mux)

	guarded := httpapi.RequireToken("static-admin-token", httpapi.WithoutLoopbackBypass(), httpapi.WithAPIKeyValidator(stubProbeValidator{
		key: secret,
		claims: rbac.APIKeyClaims{
			KeyID:             "key-grokbot",
			AllowedWorkspaces: []string{"ukar"},
			AllowedProfiles:   []string{"core"},
		},
	}))(mux)
	ts := httptest.NewServer(guarded)
	defer ts.Close()

	// Happy path.
	var out, errBuf bytes.Buffer
	code := runRemoteProbeTo([]string{"--url", ts.URL, "--key", secret, "--profile", "core", "--workspace", "ukar"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("happy path exit=%d stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	if strings.Contains(out.String(), secret) || strings.Contains(errBuf.String(), secret) {
		t.Fatal("remote-probe leaked raw API key!")
	}
	var report remoteProbeReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.ToolCount == 0 || !report.SessionClosed || report.HealthVersion != "v1.5.0" || !strings.HasSuffix(report.KeyPrefix, "...") {
		t.Fatalf("unexpected report: %+v", report)
	}

	// Unauthorized key returns exit 1.
	out.Reset()
	errBuf.Reset()
	if code := runRemoteProbeTo([]string{"--url", ts.URL, "--key", "ukar_live_wrong_key", "--profile", "core"}, &out, &errBuf); code != 1 {
		t.Fatalf("unauthorized exit=%d, want 1 out=%s", code, out.String())
	}
	if strings.Contains(out.String(), "ukar_live_wrong_key") {
		t.Fatal("remote-probe leaked rejected API key!")
	}

	// Wrong profile returns exit 1 (403).
	out.Reset()
	errBuf.Reset()
	if code := runRemoteProbeTo([]string{"--url", ts.URL, "--key", secret, "--profile", "kanban"}, &out, &errBuf); code != 1 {
		t.Fatalf("forbidden profile exit=%d, want 1 out=%s", code, out.String())
	}
	if !strings.Contains(out.String(), `"status": 403`) {
		t.Fatalf("expected 403 step detail, got %s", out.String())
	}
}
