package releasegovhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

type stubRunner struct {
	receipt  releasegov.PreflightReceipt
	policy   releasegovapp.PolicyCheckResult
	blockErr error
}

func (s stubRunner) Preflight(_ context.Context, _ releasegovapp.PreflightRequest) (releasegov.PreflightReceipt, error) {
	return s.receipt, nil
}
func (s stubRunner) PolicyCheck(_ context.Context, _ string) (releasegovapp.PolicyCheckResult, error) {
	return s.policy, nil
}
func (s stubRunner) Push(_ context.Context, _ releasegovapp.PushRequest) (releasegovapp.PushResult, error) {
	if s.blockErr != nil {
		return releasegovapp.PushResult{}, s.blockErr
	}
	return releasegovapp.PushResult{OK: true, Remote: "origin", Branch: "main"}, nil
}
func (s stubRunner) CreatePR(_ context.Context, _ releasegovapp.PRCreateRequest) (releasegovapp.PRCreateResult, error) {
	if s.blockErr != nil {
		return releasegovapp.PRCreateResult{}, s.blockErr
	}
	return releasegovapp.PRCreateResult{OK: true}, nil
}
func (s stubRunner) MergePR(_ context.Context, _ releasegovapp.PRMergeRequest) (releasegovapp.PRMergeResult, error) {
	if s.blockErr != nil {
		return releasegovapp.PRMergeResult{}, s.blockErr
	}
	return releasegovapp.PRMergeResult{OK: true}, nil
}
func (s stubRunner) HardenRepo(_ context.Context, _ releasegovapp.RepoHardenRequest) (releasegov.RepoHardenResult, error) {
	return releasegov.RepoHardenResult{Mode: "audit", IsPrivate: true}, nil
}

func TestReleaseGovHandlers(t *testing.T) {
	mux := http.NewServeMux()
	h := NewHandlers(stubRunner{
		receipt: releasegov.PreflightReceipt{Verdict: releasegov.VerdictPass, WorkspaceID: "ukar"},
		policy:  releasegovapp.PolicyCheckResult{WorkspaceID: "ukar", Valid: true},
	}, func(_ context.Context, raw string) (string, bool) {
		return raw, raw == "ukar"
	})
	h.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/release.preflight", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/release.policy-check", strings.NewReader(`{"workspace_id":"nope"}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/release.preflight", strings.NewReader(`{"workspace_id":"ukar"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}

	// Blocked push returns HTTP 422 with structured receipt payload.
	blockedMux := http.NewServeMux()
	blockedErr := &releasegov.PreflightBlockedError{Receipt: releasegov.PreflightReceipt{Verdict: releasegov.VerdictBlocked, HeadSHA: "abcdef123456"}}
	NewHandlers(stubRunner{blockErr: blockedErr}, func(_ context.Context, raw string) (string, bool) {
		return raw, raw == "ukar"
	}).Register(blockedMux)
	rec = httptest.NewRecorder()
	blockedMux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/release.push", strings.NewReader(`{"workspace_id":"ukar"}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for blocked push, got %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["receipt"] == nil {
		t.Fatalf("expected receipt in 422 body, got %s err=%v", rec.Body.String(), err)
	}
}
