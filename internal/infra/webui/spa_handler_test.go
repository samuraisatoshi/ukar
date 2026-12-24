package webui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// firstJSAsset returns the embedded path of a compiled SPA JS asset. Resilient
// to content-hash changes across builds.
func firstJSAsset(t *testing.T) string {
	t.Helper()
	var name string
	_ = fs.WalkDir(spaSub(), "assets", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".js") {
			name = p
		}
		return nil
	})
	if name == "" {
		t.Fatal("no compiled .js asset embedded under spa/assets")
	}
	return name
}

func noRedirectClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func TestRegisterSPA_ServesIndexNotRedirect(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := noRedirectClient().Get(srv.URL + "/web/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /web/ status = %d, want 200 (must not redirect)", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `id="app"`) {
		t.Fatalf("index.html missing SPA mount point id=\"app\"")
	}
}

func TestRegisterSPA_ServesAssets(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	asset := firstJSAsset(t) // e.g. assets/index-xxxx.js
	resp, err := noRedirectClient().Get(srv.URL + "/web/" + asset)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /web/%s status = %d, want 200", asset, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("asset Content-Type = %q, want javascript", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("asset Cache-Control = %q, want immutable", cc)
	}
}

func TestRegisterSPA_DeepLinkServesIndex(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := noRedirectClient().Get(srv.URL + "/web/board")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /web/board status = %d, want 200 (SPA deep link)", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `id="app"`) {
		t.Fatalf("deep link did not serve SPA index.html")
	}
}

func TestRegisterSPA_RootRedirectsToWeb(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := noRedirectClient().Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET / status = %d, want 302", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/web/" {
		t.Fatalf("GET / Location = %q, want /web/", loc)
	}
}

// /web/ is open, so the page never holds the API token, also when it is set (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
func TestRegisterSPA_NeverInjectsToken(t *testing.T) {
	t.Setenv("UKAR_API_TOKEN", "s3cr3t-value")
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/web/", "/web/kanban"} {
		resp, err := noRedirectClient().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(body), "s3cr3t-value") || strings.Contains(string(body), "__UKAR_TOKEN") {
			t.Fatalf("%s holds the API token", path)
		}
	}
}

func TestRegisterSPA_NoTokenNoInjection(t *testing.T) {
	t.Setenv("UKAR_API_TOKEN", "")
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := noRedirectClient().Get(srv.URL + "/web/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "__UKAR_TOKEN") {
		t.Fatalf("unexpected token injection when UKAR_API_TOKEN unset")
	}
}
