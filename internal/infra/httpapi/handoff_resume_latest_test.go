package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/handoff"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// stubResumeLatestSvc returns a fixed document (or ErrNotFound when notFound).
type stubResumeLatestSvc struct {
	notFound bool
	gotWS    string
}

func (s *stubResumeLatestSvc) Generate(_, _, _ string) (handoff.GenerateResult, error) {
	return handoff.GenerateResult{}, nil
}
func (s *stubResumeLatestSvc) Resume(_ string) (handoff.ResumeResult, error) {
	return handoff.ResumeResult{}, nil
}
func (s *stubResumeLatestSvc) LatestSummary(_ string) (handoff.LatestSummaryResult, error) {
	return handoff.LatestSummaryResult{}, nil
}
func (s *stubResumeLatestSvc) ResumeLatest(ws string) (handoff.ResumeResult, error) {
	s.gotWS = ws
	if s.notFound {
		return handoff.ResumeResult{}, handoff.ErrNotFound
	}
	return handoff.ResumeResult{ID: "WS_A--sess-42", SessionID: "WS_A--sess", Content: "restored-content"}, nil
}

func postResumeLatest(t *testing.T, svc *stubResumeLatestSvc, body, header string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewHandoffHandlers(svc, "BOOT_WS").Register(mux)
	req := httptest.NewRequest("POST", "/tools/handoff.resume-latest", strings.NewReader(body))
	if header != "" {
		req.Header.Set("X-Ukar-Workspace", header)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestResumeLatest_Happy(t *testing.T) {
	svc := &stubResumeLatestSvc{}
	rec := postResumeLatest(t, svc, `{"workspace_id":"WS_A"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "restored-content") {
		t.Fatalf("body missing content: %s", rec.Body.String())
	}
	if svc.gotWS != "WS_A" {
		t.Fatalf("workspace = %q, want WS_A", svc.gotWS)
	}
}

func TestResumeLatest_HeaderFallback(t *testing.T) {
	svc := &stubResumeLatestSvc{}
	rec := postResumeLatest(t, svc, `{}`, "HDR_WS")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if svc.gotWS != "HDR_WS" {
		t.Fatalf("workspace = %q, want HDR_WS (header fallback)", svc.gotWS)
	}
}

func TestResumeLatest_NotFound(t *testing.T) {
	svc := &stubResumeLatestSvc{notFound: true}
	rec := postResumeLatest(t, svc, `{"workspace_id":"WS_NONE"}`, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}
