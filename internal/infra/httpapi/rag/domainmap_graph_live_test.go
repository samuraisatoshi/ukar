package raghttp

import (
	"bytes"

	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

func TestRenderGraphHTML_LiveModeInjectsFlagAndNoLeftoverPlaceholders(t *testing.T) {
	data := dmapp.GraphData{Nodes: []dmapp.GraphNode{{ID: "a", Pkg: "a", Label: "a", Count: 1, Group: "g"}}}

	live, err := renderGraphHTML("ws", data, false, true, "/ui/domainmap-graph")
	if err != nil {
		t.Fatalf("renderGraphHTML (live): %v", err)
	}
	if !bytes.Contains(live, []byte("const LIVE_MODE = true;")) {
		t.Errorf("want LIVE_MODE=true in live-served HTML")
	}

	disk, err := renderGraphHTML("ws", data, false, false, "/ui/domainmap-graph")
	if err != nil {
		t.Fatalf("renderGraphHTML (disk): %v", err)
	}
	if !bytes.Contains(disk, []byte("const LIVE_MODE = false;")) {
		t.Errorf("want LIVE_MODE=false in disk-exported HTML")
	}

	for _, out := range [][]byte{live, disk} {
		for _, placeholder := range []string{
			"__GRAPH_DATA__", "__WORKSPACE_ID__", "__GROUP_MODE__", "__BASE_PATH__",
			"__LIVE_MODE__", "__UKAR_TOKEN_JSON__",
		} {
			if bytes.Contains(out, []byte(placeholder)) {
				t.Errorf("leftover unreplaced placeholder %s", placeholder)
			}
		}
	}
}

// No page holds the API token, in live mode or not, also when it is set (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
func TestRenderGraphHTML_NeverHoldsToken(t *testing.T) {
	t.Setenv("UKAR_API_TOKEN", "secret-value")
	for _, live := range []bool{true, false} {
		out, err := renderGraphHTML("ws", dmapp.GraphData{}, false, live, "/ui/domainmap-graph")
		if err != nil {
			t.Fatalf("renderGraphHTML: %v", err)
		}
		if !bytes.Contains(out, []byte("const UKAR_TOKEN = null;")) || bytes.Contains(out, []byte("secret-value")) {
			t.Errorf("live=%v: the page must hold no token, got: %s", live, excerptAround(out, "UKAR_TOKEN ="))
		}
	}
}
