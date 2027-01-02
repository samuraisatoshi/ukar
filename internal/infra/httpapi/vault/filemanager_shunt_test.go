package vaulthttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

func TestFileRead_ShuntGuardrail(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FILE_BASE_PATH", dir)
	lines := make([]string, 400)
	for i := range lines {
		lines[i] = "sample log line"
	}
	target := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	NewFileManagerReadHandlers(nil).Register(mux)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/tools/file.read", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Default block mode rejects unbounded read > 350 lines with HTTP 422.
	t.Setenv("UKAR_SHUNT_MODE", "block")
	t.Setenv("UKAR_SHUNT_MIN_LINES", "350")
	t.Setenv("UKAR_RECOVERY_MODE", "")
	rec := post(`{"path":"big.txt"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unbounded read code=%d want 422 body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "doc_summarize") || !strings.Contains(rec.Body.String(), "file_read-section") {
		t.Fatalf("missing redirect guidance: %s", rec.Body.String())
	}

	// Brief format also enforces shunt before reading all lines when no outline exists.
	recBrief := post(`{"path":"big.txt","format":"brief"}`)
	if recBrief.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unbounded brief read code=%d want 422 body=%s", recBrief.Code, recBrief.Body.String())
	}

	// Ranged read is allowed.
	recRanged := post(`{"path":"big.txt","offset":1,"limit":50}`)
	if recRanged.Code != http.StatusOK {
		t.Fatalf("ranged read code=%d want 200 body=%s", recRanged.Code, recRanged.Body.String())
	}

	// UKAR_SHUNT_MODE=off allows unbounded read.
	t.Setenv("UKAR_SHUNT_MODE", "off")
	recOff := post(`{"path":"big.txt"}`)
	if recOff.Code != http.StatusOK {
		t.Fatalf("off mode code=%d want 200 body=%s", recOff.Code, recOff.Body.String())
	}
}

func TestFileRead_ShuntPreservesConsultiveOutline(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FILE_BASE_PATH", dir)
	lines := make([]string, 380)
	lines[0] = "package sample"
	for i := 1; i < len(lines); i++ {
		lines[i] = "// filler"
	}
	target := filepath.Join(dir, "big.go")
	if err := os.WriteFile(target, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("UKAR_SHUNT_MODE", "block")
	h := NewFileManagerReadHandlers(nil).WithDomainMapLookup(func(_, _ string) ([]filemanager.DomainMapSymbolInfo, error) {
		return []filemanager.DomainMapSymbolInfo{{Name: "Run", Kind: "func", StartLine: 10, EndLine: 20}}, nil
	})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/file.read", bytes.NewBufferString(`{"path":"big.go"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("indexed outline code=%d want 200 body=%s", rec.Code, rec.Body.String())
	}
}
