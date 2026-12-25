package vaulthttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type stubDoingChecker struct {
	hasDoing bool
	lastWS   string
}

func (s *stubDoingChecker) HasDoingCard(_ context.Context, ws string) (bool, error) {
	s.lastWS = ws
	return s.hasDoing, nil
}

type staticRootResolver struct{ root string }

func (r staticRootResolver) RootForWorkspace(context.Context, string) (string, bool) {
	return r.root, true
}

func TestDoingCardGate_BlocksCodeWriteWithoutDoingCard(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FILE_BASE_PATH", root)
	checker := &stubDoingChecker{hasDoing: false}
	h := NewFileManagerWriteHandlers(staticRootResolver{root: root}).WithDoingCardGate(checker)
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/file.create", bytes.NewBufferString(`{"path":"pkg/main.go","overwrite":true,"sections":{"body":"package pkg"}}`))
	req.Header.Set("X-Ukar-Workspace", "remote-ws")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without doing card, got %d body=%s", rec.Code, rec.Body.String())
	}
	if checker.lastWS != "remote-ws" {
		t.Fatalf("expected checker called for remote-ws, got %q", checker.lastWS)
	}

	// Code files inside exempt doc directories MUST still be blocked without a doing card.
	_ = os.MkdirAll(filepath.Join(root, "docs"), 0o755)
	reqDocCode := httptest.NewRequest(http.MethodPost, "/tools/file.create", bytes.NewBufferString(`{"path":"docs/exploit.go","overwrite":true,"sections":{"body":"package docs"}}`))
	reqDocCode.Header.Set("X-Ukar-Workspace", "remote-ws")
	recDocCode := httptest.NewRecorder()
	mux.ServeHTTP(recDocCode, reqDocCode)
	if recDocCode.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for docs/exploit.go without doing card, got %d body=%s", recDocCode.Code, recDocCode.Body.String())
	}

	checker.hasDoing = true
	req2 := httptest.NewRequest(http.MethodPost, "/tools/file.create", bytes.NewBufferString(`{"path":"pkg/main.go","overwrite":true,"sections":{"body":"package pkg"}}`))
	req2.Header.Set("X-Ukar-Workspace", "remote-ws")
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusCreated {
		t.Fatalf("expected 201 with doing card, got %d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestDoingCardGate_AllowsGovernanceAndVaultDocsWithoutDoingCard(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FILE_BASE_PATH", root)
	checker := &stubDoingChecker{hasDoing: false}
	h := NewFileManagerWriteHandlers(staticRootResolver{root: root}).WithDoingCardGate(checker)
	mux := http.NewServeMux()
	h.Register(mux)

	for _, rel := range []string{"docs/Decisions.md", ".ukar/state.json", "spec/test.spock"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755)
		body := `{"path":"` + rel + `","overwrite":true,"sections":{"body":"ok"}}`
		req := httptest.NewRequest(http.MethodPost, "/tools/file.create", bytes.NewBufferString(body))
		req.Header.Set("X-Ukar-Workspace", "remote-ws")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected governance path %s allowed without doing card, got %d body=%s", rel, rec.Code, rec.Body.String())
		}
	}
}

func TestDoingCardGate_GuardsFileFormatJYTAndXP(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FILE_BASE_PATH", root)
	_ = os.WriteFile(filepath.Join(root, "cfg.json"), []byte(`{"items":[]}`), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cfg.yaml"), []byte("a: 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cfg.toml"), []byte("a = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cfg.xml"), []byte("<root><a>1</a></root>"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "cfg.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>a</key><string>1</string></dict></plist>`), 0o644)

	checker := &stubDoingChecker{hasDoing: false}
	res := staticRootResolver{root: root}
	mux := http.NewServeMux()
	NewFileFormatJYTHandlers().WithWorkspaceRoots(res).WithDoingCardGate(checker).Register(mux)
	NewFileFormatXPHandlers().WithWorkspaceRoots(res).WithDoingCardGate(checker).Register(mux)

	cases := []struct {
		endpoint string
		body     string
	}{
		{"/tools/json.array-push", `{"file_path":"cfg.json","key":"items","value":"x"}`},
		{"/tools/yaml.delete-key", `{"file_path":"cfg.yaml","key":"a"}`},
		{"/tools/toml.set", `{"file_path":"cfg.toml","key":"a","value":"2"}`},
		{"/tools/xml.set", `{"file_path":"cfg.xml","key":"a","value":"2"}`},
		{"/tools/plist.set", `{"file_path":"cfg.plist","key":"a","value":"2"}`},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, tc.endpoint, bytes.NewBufferString(tc.body))
		req.Header.Set("X-Ukar-Workspace", "remote-ws")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s without doing card, got %d body=%s", tc.endpoint, rec.Code, rec.Body.String())
		}
	}
}
