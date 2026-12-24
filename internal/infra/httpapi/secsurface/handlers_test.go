package secsurfacehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type fakeChecker struct{ err error }

func (f fakeChecker) Check(_ context.Context, ws, rev string) (secsurfaceapp.CheckOutput, error) {
	if f.err != nil {
		return secsurfaceapp.CheckOutput{}, f.err
	}
	return secsurfaceapp.CheckOutput{Key: ws + "@" + rev, Ref: secsurfaceapp.RefPrefix + ws + "@" + rev,
		Summary: secsurface.Summary{Fail: 1}, Failing: []string{"critical c1"}}, nil
}

func call(t *testing.T, c Checker, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandlers(c, func(_ context.Context, raw string) (string, bool) {
		if strings.EqualFold(raw, "WS") {
			return "WS", true
		}
		return "", false
	}).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/security.surface-check", strings.NewReader(body)))
	return rec
}

func TestSurfaceCheckRoute(t *testing.T) {
	rec := call(t, fakeChecker{}, `{"workspace_id":"WS","sha":"abc"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ref":"ref:secsurf-report:WS@abc"`) || !strings.Contains(rec.Body.String(), `"summary"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(t, fakeChecker{}, `{"workspace_id":"ws","sha":"abc"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ref":"ref:secsurf-report:WS@abc"`) {
		t.Errorf("a lower-case id must give the canonical key: %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, fakeChecker{}, `{"workspace_id":"NOPE","sha":"abc"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown workspace: %d", rec.Code)
	}
	if rec := call(t, fakeChecker{}, `{"workspace_id":"WS"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing sha: %d", rec.Code)
	}
	rec = call(t, fakeChecker{err: errors.New("commit \"x\" is not in the local repository")}, `{"workspace_id":"WS","sha":"x"}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not in the local repository") {
		t.Errorf("error: %d %s", rec.Code, rec.Body)
	}
}
