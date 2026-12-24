package webui_test

import (
	"io"
	"net/http"
	"os"

	"regexp"
	"strings"
	"testing"
)

// CD-WEBUI-GUIDES-NOT-MOUNTED. The guide handler had its own tests and passed them while nothing in the core ever
// mounted it: every guide address fell through to the console's catch-all and returned the Mission Control shell
// with a 200. These tests go through the registration the core actually runs (NewUIHandlers(...).Register, see
// newTestSrv) and check that the guides, not the shell, answer.

// guideMarkers are structural fragments that only the guide pages contain, so the checks do not depend on wording.
var guideMarkers = map[string]string{
	"/web/guides/quick-setup-guide.html":   `id="chapters-pt"`,
	"/web/guides/full-detailed-guide.html": `id="tools-map"`,
}

func guideTestServer(t *testing.T) string {
	t.Helper()
	srv := newTestSrv(t)
	t.Cleanup(srv.Close)
	return srv.URL
}

// requireGuide fails unless the address answers with a guide page and not with the console shell.
func requireGuide(t *testing.T, baseURL, path string) {
	t.Helper()
	resp, err := http.Get(baseURL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	text := string(body)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET %s = %d, want 200", path, resp.StatusCode)
		return
	}
	if strings.Contains(text, `type="module"`) {
		t.Errorf("GET %s returned the Mission Control shell (it loads the SPA as a module), not a guide", path)
		return
	}
	if want := guideMarkers[path]; !strings.Contains(text, want) {
		t.Errorf("GET %s does not contain the guide marker %q: the guide is not what answers this address", path, want)
	}
}

func TestGuides_AreMountedByTheRegistrationTheCoreRuns(t *testing.T) {
	base := guideTestServer(t)
	for path := range guideMarkers {
		requireGuide(t, base, path)
	}
}

// Every address the sidebar links to must open a guide.
func TestGuides_EverySidebarLinkOpensAGuide(t *testing.T) {
	source, err := os.ReadFile("../../../ukar-web/src/guides.ts")
	if err != nil {
		t.Fatalf("read the sidebar's guide list: %v", err)
	}
	links := regexp.MustCompile(`href:\s*'(/web/guides/[^']+)'`).FindAllStringSubmatch(string(source), -1)
	if len(links) == 0 {
		t.Fatal("no guide links found in ukar-web/src/guides.ts")
	}

	base := guideTestServer(t)
	for _, m := range links {
		if _, known := guideMarkers[m[1]]; !known {
			t.Errorf("the sidebar links to %s, which this test has no guide marker for: add it", m[1])
			continue
		}
		requireGuide(t, base, m[1])
	}
}
