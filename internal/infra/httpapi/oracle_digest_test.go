package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/oracledigest"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

type fakeDigestInference struct {
	response string
}

func (f *fakeDigestInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return f.response, nil
}

func newOracleDigestTestServer(t *testing.T, llmResponse string) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	svc := oracledigest.NewDigestService(&fakeDigestInference{response: llmResponse})
	backfill := oracledigest.NewBackfillService(svc, dir)
	mux := http.NewServeMux()
	NewOracleDigestHandlers(svc, backfill, dir).Register(mux)
	return httptest.NewServer(mux), dir
}

func postOracleDigest(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/tools/oracle.digest-generate", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST oracle.digest-generate: %v", err)
	}
	return resp
}

func postOracleDigestBackfill(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/tools/oracle.digest-backfill", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST oracle.digest-backfill: %v", err)
	}
	return resp
}

func TestOracleDigestGenerate_Success(t *testing.T) {
	srv, dir := newOracleDigestTestServer(t, "  Digest denso em um parágrafo.  ")
	defer srv.Close()
	if err := os.WriteFile(filepath.Join(dir, "antagonist-gate.md"), []byte("domain: governance\n\n## antagonist-gate\n\nTexto original da seção.\n"), 0o644); err != nil {
		t.Fatalf("write fixture guide: %v", err)
	}

	resp := postOracleDigest(t, srv, `{"guide_slug":"antagonist-gate","section_slug":"antagonist-gate"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out["digest"] != "Digest denso em um parágrafo." {
		t.Errorf("digest = %q, want trimmed model output", out["digest"])
	}
	if out["guide_slug"] != "antagonist-gate" || out["section_slug"] != "antagonist-gate" {
		t.Errorf("response echo = %+v, want guide_slug/section_slug echoed back", out)
	}
}

func TestOracleDigestGenerate_UnknownGuide_Returns404(t *testing.T) {
	srv, _ := newOracleDigestTestServer(t, "irrelevant")
	defer srv.Close()

	resp := postOracleDigest(t, srv, `{"guide_slug":"does-not-exist","section_slug":"overview"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestOracleDigestGenerate_UnknownSection_Returns404(t *testing.T) {
	srv, dir := newOracleDigestTestServer(t, "irrelevant")
	defer srv.Close()
	if err := os.WriteFile(filepath.Join(dir, "workspace.md"), []byte("domain: governance\n\n## workspace\n\nTexto.\n"), 0o644); err != nil {
		t.Fatalf("write fixture guide: %v", err)
	}

	resp := postOracleDigest(t, srv, `{"guide_slug":"workspace","section_slug":"nao-existe"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestOracleDigestGenerate_MissingParams_Returns400(t *testing.T) {
	srv, _ := newOracleDigestTestServer(t, "irrelevant")
	defer srv.Close()

	resp := postOracleDigest(t, srv, `{"guide_slug":"","section_slug":""}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestOracleDigestBackfill_Success_WritesDigestGuide(t *testing.T) {
	srv, dir := newOracleDigestTestServer(t, "Digest denso.")
	defer srv.Close()
	if err := os.WriteFile(filepath.Join(dir, "demo.md"), []byte("domain: governance\n\n## overview\n\nTexto original.\n"), 0o644); err != nil {
		t.Fatalf("write fixture guide: %v", err)
	}

	resp := postOracleDigestBackfill(t, srv, `{"guide_slugs":["demo"]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Processed int              `json:"processed"`
		Results   []map[string]any `json:"results"`
		Errors    []map[string]any `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Processed != 1 || len(out.Errors) != 0 {
		t.Fatalf("response = %+v, want processed=1 errors=[]", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo-digest.md")); err != nil {
		t.Fatalf("digest guide not written: %v", err)
	}
}

func TestOracleDigestBackfill_PartialFailure_DoesNotAbortBatch(t *testing.T) {
	srv, dir := newOracleDigestTestServer(t, "Digest denso.")
	defer srv.Close()
	if err := os.WriteFile(filepath.Join(dir, "good.md"), []byte("domain: governance\n\n## overview\n\nTexto original.\n"), 0o644); err != nil {
		t.Fatalf("write fixture guide: %v", err)
	}

	resp := postOracleDigestBackfill(t, srv, `{"guide_slugs":["does-not-exist","good"]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (partial failure must not fail the whole batch)", resp.StatusCode)
	}
	var out struct {
		Processed int              `json:"processed"`
		Errors    []map[string]any `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Processed != 1 || len(out.Errors) != 1 {
		t.Fatalf("response = %+v, want processed=1 errors=[1 item]", out)
	}
}

func TestOracleDigestBackfill_EmptyGuideSlugs_Returns400(t *testing.T) {
	srv, _ := newOracleDigestTestServer(t, "irrelevant")
	defer srv.Close()

	resp := postOracleDigestBackfill(t, srv, `{"guide_slugs":[]}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestExtractGuideSection(t *testing.T) {
	doc := "domain: governance\n\n## a\n\ncorpo a\n\n## b\n\ncorpo b\n"
	body, ok := extractGuideSection(doc, "a")
	if !ok || body != "corpo a" {
		t.Errorf("extractGuideSection(a) = (%q, %v), want (\"corpo a\", true)", body, ok)
	}
	_, ok = extractGuideSection(doc, "c")
	if ok {
		t.Error("extractGuideSection(c) = true, want false (no such section)")
	}
}
