package datahttp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// ── confineCSVPath unit tests ─────────────────────────────────────────────────

func TestConfineCSVPath_RootUnset_Rejected(t *testing.T) {
	_, err := confineCSVPath("", "some/file.csv")
	if err == nil {
		t.Fatal("expected error when root is empty, got nil")
	}
}

func TestConfineCSVPath_SiblingEscape_Rejected(t *testing.T) {
	// /srv/ws-secret shares the prefix "/srv/ws" but is a sibling, not a child.
	_, err := confineCSVPath("/srv/ws", "/srv/ws-secret/x.csv")
	if err == nil {
		t.Fatal("expected error for sibling escape /srv/ws-secret, got nil")
	}
}

func TestConfineCSVPath_AbsoluteOutside_Rejected(t *testing.T) {
	_, err := confineCSVPath("/srv/ws", "/etc/passwd")
	if err == nil {
		t.Fatal("expected error for absolute path outside root, got nil")
	}
}

func TestConfineCSVPath_ExactRoot_Allowed(t *testing.T) {
	tmp := t.TempDir()
	got, err := confineCSVPath(tmp, tmp)
	if err != nil {
		t.Fatalf("unexpected error for exact root equality: %v", err)
	}
	if got != filepath.Clean(tmp) {
		t.Fatalf("expected %q, got %q", tmp, got)
	}
}

func TestConfineCSVPath_ValidChild_Allowed(t *testing.T) {
	tmp := t.TempDir()
	child := filepath.Join(tmp, "data.csv")
	got, err := confineCSVPath(tmp, child)
	if err != nil {
		t.Fatalf("unexpected error for valid child path: %v", err)
	}
	if got != filepath.Clean(child) {
		t.Fatalf("expected %q, got %q", child, got)
	}
}

func TestConfineCSVPath_TraversalDotDot_Rejected(t *testing.T) {
	tmp := t.TempDir()
	bad := filepath.Join(tmp, "..", "..", "etc", "passwd")
	_, err := confineCSVPath(tmp, bad)
	if err == nil {
		t.Fatal("expected error for ../.. traversal, got nil")
	}
}

// ── HTTP handler integration tests ────────────────────────────────────────────

// postCSVQuery sends a POST /tools/data.csv-query request and returns the response recorder.
func postCSVQuery(t *testing.T, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/data.csv-query", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h := NewDataCsvHandlers()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rr, req)
	return rr
}

// TestCsvHandler_RootUnset_Returns400 confirms fail-closed: without env var the handler rejects.
func TestCsvHandler_RootUnset_Returns400(t *testing.T) {
	t.Setenv("UKAR_WORKSPACE_ROOT", "")
	rr := postCSVQuery(t, map[string]any{"file_path": "/etc/passwd"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d — body: %s", rr.Code, rr.Body.String())
	}
}

// TestCsvHandler_SiblingEscape_Returns400 verifies sibling path /srv/ws-secret is blocked.
func TestCsvHandler_SiblingEscape_Returns400(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("UKAR_WORKSPACE_ROOT", tmp)
	// construct a sibling: parent dir + suffix that shares the prefix
	parent := filepath.Dir(tmp)
	sibling := parent + "-secret"
	rr := postCSVQuery(t, map[string]any{"file_path": filepath.Join(sibling, "x.csv")})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for sibling escape, got %d — body: %s", rr.Code, rr.Body.String())
	}
}

// TestCsvHandler_AbsoluteOutside_Returns400 verifies absolute paths outside root are blocked.
func TestCsvHandler_AbsoluteOutside_Returns400(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("UKAR_WORKSPACE_ROOT", tmp)
	rr := postCSVQuery(t, map[string]any{"file_path": "/etc/passwd"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for absolute path outside root, got %d — body: %s", rr.Code, rr.Body.String())
	}
}

// TestCsvHandler_ValidCSV_Returns200 verifies a clean CSV within root is served.
func TestCsvHandler_ValidCSV_Returns200(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("UKAR_WORKSPACE_ROOT", tmp)

	csvPath := filepath.Join(tmp, "test.csv")
	if err := os.WriteFile(csvPath, []byte("name,age\nalice,30\nbob,25\n"), 0600); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	rr := postCSVQuery(t, map[string]any{"file_path": csvPath})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d — body: %s", rr.Code, rr.Body.String())
	}
	var resp dataCsvQueryResp
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Count != 2 {
		t.Fatalf("expected 2 rows, got %d", resp.Count)
	}
}

// TestCsvHandler_MalformedCSV_Returns422 verifies csv.ParseError maps to 422.
func TestCsvHandler_MalformedCSV_Returns422(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("UKAR_WORKSPACE_ROOT", tmp)

	// Write a CSV with inconsistent field count — csv.NewReader with LazyQuotes=false
	// will return a *csv.ParseError on the mismatched row.
	csvPath := filepath.Join(tmp, "bad.csv")
	// header has 2 fields, row has 3 — triggers ErrFieldCount
	if err := os.WriteFile(csvPath, []byte("a,b\n1,2,3\n"), 0600); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	rr := postCSVQuery(t, map[string]any{"file_path": csvPath})
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for malformed CSV, got %d — body: %s", rr.Code, rr.Body.String())
	}
}
