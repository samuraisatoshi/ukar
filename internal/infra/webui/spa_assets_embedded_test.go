package webui

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"
	"testing"
)

var (
	spaRefAttr   = regexp.MustCompile(`(?i)(?:src|href)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	spaRefScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// embeddedSPARefs lists the files index.html references, relative to the SPA root,
// with the same rules as scripts/lib/spa-build.sh (external and data: URLs skipped).
func embeddedSPARefs(t *testing.T, index []byte) []string {
	t.Helper()
	seen := map[string]bool{}
	var refs []string
	for _, m := range spaRefAttr.FindAllSubmatch(index, -1) {
		raw := string(m[1]) + string(m[2])
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			raw = raw[:i]
		}
		var rel string
		switch {
		case raw == "", strings.HasPrefix(raw, "//"), spaRefScheme.MatchString(raw):
			continue
		case strings.HasPrefix(raw, "/web/"):
			rel = strings.TrimPrefix(raw, "/web/")
		case strings.HasPrefix(raw, "/"):
			t.Errorf("index.html reference %q points outside the /web/ mount", raw)
			continue
		default:
			rel = path.Clean(raw)
		}
		if rel == "" || rel == "." {
			continue
		}
		if rel == ".." || strings.HasPrefix(rel, "../") {
			t.Errorf("index.html reference %q escapes the SPA root", raw)
			continue
		}
		if !seen[rel] {
			seen[rel] = true
			refs = append(refs, rel)
		}
	}
	return refs
}

func getBody(t *testing.T, c *http.Client, url string) (int, []byte) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp.StatusCode, body
}

// TestEmbeddedSPA_ServesEveryReferencedAsset fails when the embedded index.html references
// a file the binary does not carry, as a release built without the SPA step does.
func TestEmbeddedSPA_ServesEveryReferencedAsset(t *testing.T) {
	mux := http.NewServeMux()
	registerSPA(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	status, index := getBody(t, srv.Client(), srv.URL+"/web/")
	if status != http.StatusOK {
		t.Fatalf("GET /web/ status = %d, want 200", status)
	}
	refs := embeddedSPARefs(t, index)
	if len(refs) == 0 {
		t.Fatal("embedded index.html references no built asset: it is the neutral placeholder or an empty SPA build (run make build-web before building the host binary)")
	}

	sub := spaSub()
	hasJS := false
	for _, rel := range refs {
		if strings.HasSuffix(rel, ".js") || strings.HasSuffix(rel, ".mjs") {
			hasJS = true
		}
		want, err := fs.ReadFile(sub, rel)
		if err != nil {
			t.Errorf("index.html references %q but it is not embedded: %v", rel, err)
			continue
		}
		if len(want) == 0 {
			t.Errorf("embedded %q is empty", rel)
			continue
		}
		code, got := getBody(t, srv.Client(), srv.URL+"/web/"+rel)
		if code != http.StatusOK {
			t.Errorf("GET /web/%s status = %d, want 200", rel, code)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("GET /web/%s returned %d bytes that are not the embedded file (SPA index fallback?)", rel, len(got))
		}
	}
	if !hasJS {
		t.Fatal("embedded index.html references no JavaScript entry")
	}
}
