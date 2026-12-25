package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The open set is pinned: a change needs a reviewed edit here (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
func TestOpenPathListsArePinned(t *testing.T) {
	if !reflect.DeepEqual(unauthenticatedExact, []string{"/", "/web", "/health", "/auth/login"}) {
		t.Errorf("exact open paths changed: %v", unauthenticatedExact)
	}
	if !reflect.DeepEqual(unauthenticatedPrefixes, []string{"/web/", "/ui/assets/"}) {
		t.Errorf("open prefixes changed: %v", unauthenticatedPrefixes)
	}
}

// A path trick through an open prefix never reaches a protected handler with no token, on the real mux.
func TestPathTricksDoNotReachProtectedHandlers(t *testing.T) {
	var hit []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ui/assets/", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/ui/api/pty/sessions", func(w http.ResponseWriter, r *http.Request) {
		hit = append(hit, r.URL.Path)
		w.WriteHeader(http.StatusOK)
	})
	h := RequireToken("tok")(mux)
	for _, p := range []string{"/ui/assets/../api/pty/sessions", "/web/../ui/api/pty/sessions", "//ui/api/pty/sessions",
		"/ui/assets/%2E%2E/api/pty/sessions", "/ui/assets/..%2Fapi/pty/sessions", "/ui/assets/./../api/pty/sessions", "/ui/api/pty/sessions"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, p, nil))
			if rec.Code >= 200 && rec.Code < 300 {
				t.Errorf("%s %s off loopback with no token answered %d", method, p, rec.Code)
			}
		}
	}
	if len(hit) != 0 {
		t.Errorf("the protected handler ran for %v", hit)
	}
}

func TestIsOpenPathRefusesDotAndEmptySegments(t *testing.T) {
	for _, p := range []string{"/web/../x", "/web/./x", "/web//x", "/web/..", "/ui/assets/."} {
		if isOpenPath(p) {
			t.Errorf("%q must not be open", p)
		}
	}
}

var routeLiteral = regexp.MustCompile(`\.Handle(?:Func)?\(\s*("[^"]*"|[^,)]+)`)

// Each route under an open prefix is a literal pattern in this list. A new one needs a reviewed edit here.
func TestRoutesUnderOpenPrefixesArePinned(t *testing.T) {
	want := []string{"GET /", "GET /health", "GET /ui/assets/", "GET /web", "GET /web/", "GET /web/assets/", "GET /web/favicon.svg", "GET /web/guides/",
		"GET /web/guides/full-detailed-guide.html", "GET /web/guides/quick-setup-guide.html", "POST /auth/login"}
	root := filepath.Join("..", "..", "..")
	var got []string
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range routeLiteral.FindAllStringSubmatch(string(src), -1) {
				arg := strings.TrimSpace(m[1])
				if !strings.HasPrefix(arg, `"`) {
					continue // a variable pattern; the open prefixes hold only literal routes
				}
				pat := strings.Trim(arg, `"`)
				route := pat[strings.Index(pat, "/"):]
				if isOpenPath(route) {
					got = append(got, pat)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("routes under an open prefix:\n got  %v\n want %v", got, want)
	}
}
