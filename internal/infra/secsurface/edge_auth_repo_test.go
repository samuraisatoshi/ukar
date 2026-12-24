package secsurfaceinfra

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// openRoutes maps each route that skips the API token to the source line that registers it and to its domain map
// handler. An empty handler is a stdlib FileServer with no domain map entity. The list holds the same 8 routes as
// httpapi.TestRoutesUnderOpenPrefixesArePinned (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
var openRoutes = []struct{ file, line, handler string }{
	{"internal/app/server.go", `mux.HandleFunc("GET /health", httpapi.HealthHandler(`, "github.com/samuraisatoshi/ukar/internal/infra/httpapi.HealthHandler"},
	{"internal/app/server.go", `mux.HandleFunc("POST /auth/login", httpapi.LoginHandler(`, "github.com/samuraisatoshi/ukar/internal/infra/httpapi.LoginHandler"},
	{"internal/infra/webui/spa_handler.go", `mux.HandleFunc("GET /web/", serveSPAIndex(`, "github.com/samuraisatoshi/ukar/internal/infra/webui.serveSPAIndex"},
	{"internal/infra/webui/spa_handler.go", `mux.Handle("GET /web/assets/", cacheImmutable(`, "github.com/samuraisatoshi/ukar/internal/infra/webui.cacheImmutable"},
	{"internal/infra/webui/guides_handler.go", `mux.HandleFunc("GET /web/guides/quick-setup-guide.html", serveTemplate(`, "github.com/samuraisatoshi/ukar/internal/infra/webui.registerGuides"},
	{"internal/infra/webui/guides_handler.go", `mux.HandleFunc("GET /web/guides/full-detailed-guide.html", serveTemplate(`, "github.com/samuraisatoshi/ukar/internal/infra/webui.registerGuides"},
	{"internal/infra/webui/guides_handler.go", `mux.Handle("GET /web/guides/", http.StripPrefix("/web/guides/", http.FileServerFS(`, ""},
	{"internal/infra/webui/handlers.go", `mux.Handle("GET /ui/assets/", http.StripPrefix("/ui/assets/", http.FileServerFS(`, ""},
}

// The UKAR edge-auth file excludes exactly the handlers of the open routes, and covers webui.
func TestRepoEdgeAuthExcludesOnlyOpenRouteHandlers(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	edgeAuthPath := filepath.Join(root, ".ukar", "security-surface", "edge-auth.yaml")
	raw, err := os.ReadFile(edgeAuthPath)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := ParseEdgeAuth(raw)
	if err != nil {
		t.Fatalf("parse the repo edge-auth file: %v", err)
	}
	seen := map[string]bool{}
	var want []string
	for _, r := range openRoutes {
		src, err := os.ReadFile(filepath.Join(root, r.file))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), r.line) {
			t.Errorf("%s no longer has %s", r.file, r.line)
		}
		if r.handler != "" && !seen[r.handler] {
			seen[r.handler] = true
			want = append(want, r.handler)
		}
	}
	sort.Strings(want)
	for _, w := range auth.Wrappers {
		got := append([]string(nil), w.ExcludeHandlers...)
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s excludes %v, want only the open route handlers %v", w.FQN, got, want)
		}
		if len(w.ExcludePackages) != 0 {
			t.Errorf("%s excludes packages %v: a /ui/ route needs the token now", w.FQN, w.ExcludePackages)
		}
		if !w.Guards("github.com/samuraisatoshi/ukar/internal/infra/webui.UIHandlers.handleDashboard") {
			t.Errorf("%s does not cover webui", w.FQN)
		}
	}
}
