//go:build smoke

package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/webui"
)

// newUI051Srv builds a test server with all UI handlers and nil dependencies
// (pool=nil, wsRepo=nil, cardReader=nil) — sufficient for structural smoke tests.
func newUI051Srv(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	webui.NewUIHandlers(nil, "", nil, nil, "").Register(mux)
	return httptest.NewServer(mux)
}

func TestWebUI051(t *testing.T) {
	srv := newUI051Srv(t)
	defer srv.Close()
	client := &http.Client{
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	t.Run("UI01_Dashboard_HTML", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/dashboard")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type=%q, want text/html", ct)
		}
	})

	t.Run("UI02_Workspaces_HTML", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/workspaces")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type=%q, want text/html", ct)
		}
	})

	t.Run("UI03_Kanban_HTML", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/kanban")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type=%q, want text/html", ct)
		}
	})

	t.Run("UI04_ADOSync_HTML", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/ado-sync")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("Content-Type=%q, want text/html", ct)
		}
	})

	t.Run("UI05_RootRedirect", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("expected 302 redirect, got %d", resp.StatusCode)
		}
	})

	t.Run("SEC-U01_XFrameOptions", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/dashboard")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("X-Frame-Options=%q, want DENY", got)
		}
	})

	t.Run("SEC-U02_CSP_Present", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/dashboard")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Error("Content-Security-Policy header missing")
		}
	})

	t.Run("SEC-U03_XContentTypeOptions", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/dashboard")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("X-Content-Type-Options=%q, want nosniff", got)
		}
	})

	t.Run("SEC-U04_NoSecretInHTML_WorkspaceDetail", func(t *testing.T) {
		// With nil wsRepo, detail returns 404 — verify no secrets leak in 404 body.
		resp, err := client.Get(srv.URL + "/ui/workspaces/any-id")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		bodyStr := string(body)
		// Ensure raw secret sentinel patterns don't appear in any response body.
		for _, dangerous := range []string{"password=", "secret=", "token="} {
			if strings.Contains(strings.ToLower(bodyStr), dangerous) {
				t.Errorf("response body contains potential secret pattern %q", dangerous)
			}
		}
	})

	t.Run("UI06_Assets_htmx", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/assets/htmx.min.js")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for htmx.min.js, got %d", resp.StatusCode)
		}
	})

	t.Run("UI07_HealthSummary_JSON", func(t *testing.T) {
		resp, err := client.Get(srv.URL + "/ui/api/health-summary")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("Content-Type=%q, want application/json", ct)
		}
	})
}
