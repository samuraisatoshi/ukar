package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The real packs, the TBox and the marker vocabulary wire into one check service with no database call.
func TestBuildSecSurfCheckWiresTheRealPacks(t *testing.T) {
	t.Chdir("../..")
	svc, err := buildSecSurfCheck(coreDeps{})
	if err != nil || svc == nil {
		t.Fatalf("wire: %v", err)
	}
}

// A load failure keeps the route and answers 503, never a pass. The cause goes to the ukar-core log.
func TestRegisterSecSurfAnswers503WhenThePacksDoNotLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	mux := http.NewServeMux()
	registerSecSurf(coreDeps{logger: quietLogger()}, mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/security.surface-check", strings.NewReader(`{"workspace_id":"W","sha":"x"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
