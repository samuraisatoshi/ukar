package webui

import (
	"net/http"
	"net/http/httptest"
	"os"

	"regexp"
	"sort"
	"strings"
	"testing"
)

// Console navigation guard (CD-WEB-GUIDE-LINKS-NAV). Mission Control links to the two HTML guides that
// ukar-core serves outside the console router. The console is TypeScript and the routes live in Go, so the
// only thing that keeps them from drifting apart is this test: it reads both sources.

const (
	navGuidesSource  = "../../../ukar-web/src/guides.ts"
	navSidebarSource = "../../../ukar-web/src/components/kb-nav-sidebar.ts"
	navHandlerSource = "guides_handler.go"
)

func readNavSource(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s (the console navigation is pinned to it): %v", path, err)
	}
	return string(b)
}

func navMatches(t *testing.T, re *regexp.Regexp, doc, what string) []string {
	t.Helper()
	var out []string
	for _, m := range re.FindAllStringSubmatch(doc, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		t.Fatalf("no %s found", what)
	}
	sort.Strings(out)
	return out
}

func TestConsoleGuideLinks_TargetsAreTheRoutesTheCoreServes(t *testing.T) {
	served := navMatches(t, regexp.MustCompile(`"GET (/web/guides/[a-z-]+\.html)"`), readNavSource(t, navHandlerSource), "guide routes registered by the core")
	linked := navMatches(t, regexp.MustCompile(`href:\s*'(/web/guides/[^']+)'`), readNavSource(t, navGuidesSource), "guide links listed by the console")

	if strings.Join(served, " ") != strings.Join(linked, " ") {
		t.Fatalf("console links %v differ from the guide routes the core serves %v", linked, served)
	}

	mux := http.NewServeMux()
	registerGuides(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range linked {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("console links to %s but the core answers %d", path, resp.StatusCode)
		}
	}
}

func TestConsoleGuideLinks_SidebarRendersSafeAccessibleAnchors(t *testing.T) {
	sidebar := readNavSource(t, navSidebarSource)

	for name, want := range map[string]string{
		"imports the shared guide list":                 `from '../guides'`,
		"renders every guide from the list":             "GUIDE_LINKS.map(",
		"opens in a new tab":                            `target="_blank"`,
		"gives the new tab no access to the console":    `rel="noopener noreferrer"`,
		"tells assistive technology it opens a new tab": "opens in a new tab",
	} {
		if !strings.Contains(sidebar, want) {
			t.Errorf("sidebar %s: missing %q", name, want)
		}
	}
}
