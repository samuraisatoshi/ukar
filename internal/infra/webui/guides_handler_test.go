package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRegisterGuides_ParabokIsExternal: both curated pages name parabok as the
// external replacement for discontinued ACVC, with its source, Homebrew install,
// and MCP server. No template action is left unrendered.
func TestRegisterGuides_ParabokIsExternal(t *testing.T) {
	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, page := range []string{"quick-setup-guide.html", "full-detailed-guide.html"} {
		resp, err := http.Get(srv.URL + "/web/guides/" + page)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		html := string(body)
		for _, want := range []string{"github.com/samuraisatoshi/parabok", "brew install samuraisatoshi/tap/parabok", "parabok mcp", "v0.6.0"} {
			if !strings.Contains(html, want) {
				t.Errorf("%s: missing %q", page, want)
			}
		}
		for _, gone := range []string{"github.com/samuraisatoshi/acvc", "acvc mcp", "port nativo em Go", "native Go port", "acvc_seed", "acvc.seed", "{{"} {
			if strings.Contains(html, gone) {
				t.Errorf("%s: still contains %q", page, gone)
			}
		}
	}
}

func TestRegisterGuides_ServesQuickSetupGuide(t *testing.T) {
	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/web/guides/quick-setup-guide.html")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /web/guides/quick-setup-guide.html status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Ukar") {
		t.Fatalf("quick-setup-guide.html missing expected content")
	}
}

func TestRegisterGuides_ServesFullDetailedGuide(t *testing.T) {
	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/web/guides/full-detailed-guide.html")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /web/guides/full-detailed-guide.html status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Ukar") {
		t.Fatalf("full-detailed-guide.html missing expected content")
	}
}

func TestRegisterGuides_UnknownPathIs404(t *testing.T) {
	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/web/guides/does-not-exist.html")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET unknown guide status = %d, want 404", resp.StatusCode)
	}
}
