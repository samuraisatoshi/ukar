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
