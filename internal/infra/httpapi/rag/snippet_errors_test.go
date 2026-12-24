package raghttp

// rag.snippet fails closed without a workspace (FILE_BASE_PATH is never a fallback)
// and its error bodies never carry an absolute path (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// knownRoots answers only for the workspaces it lists.
type knownRoots map[string][]string

func (k knownRoots) RootsForWorkspace(_ context.Context, ws string) ([]string, error) {
	return k[ws], nil
}

func TestSnippet_FailsClosedWithoutWorkspace(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("l1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A set FILE_BASE_PATH that holds the file must change nothing now.
	t.Setenv("FILE_BASE_PATH", root)
	wired := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(knownRoots{"ws": {root}}).Register(wired)
	unwired := http.NewServeMux()
	NewRAGSnippetHandlers().Register(unwired)

	body := `{"path":"a.go","start_line":1,"end_line":1}`
	cases := []struct {
		name, ws string
		mux      *http.ServeMux
		want     int
		msg      string
	}{
		{"known workspace", "ws", wired, http.StatusOK, `"text":"l1"`},
		{"no header", "", wired, http.StatusBadRequest, "X-Ukar-Workspace header is required"},
		{"blank header", "   ", wired, http.StatusBadRequest, "X-Ukar-Workspace header is required"},
		{"unknown workspace", "nope", wired, http.StatusBadRequest, "is unknown"},
		{"no roots wired", "ws", unwired, http.StatusBadRequest, "no workspace roots wired"},
		{"no header, no roots wired", "", unwired, http.StatusBadRequest, "X-Ukar-Workspace header is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, _ := wireCall(t, tc.mux, "/tools/rag.snippet", body, tc.ws)
			if code != tc.want || !strings.Contains(out, tc.msg) {
				t.Fatalf("want %d with %q, got %d: %s", tc.want, tc.msg, code, out)
			}
		})
	}
}

func TestSnippet_ErrorBodiesCarryNoAbsolutePath(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "")
	root, outside := t.TempDir(), t.TempDir()
	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".env", 4)
	write("big.go", 9<<20)
	write("noperm.go", 4)
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "s.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, "noperm.go"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "noperm.go"), 0o644) })
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(knownRoots{"ws": {root}}).Register(mux)

	cases := []struct {
		name, path string
		want       int
		msg        string
	}{
		{"outside", filepath.Join(outside, "s.go"), http.StatusBadRequest, "outside the workspace roots"},
		{"directory", filepath.Join(root, "dir"), http.StatusBadRequest, "not a regular file"},
		{"sensitive", filepath.Join(root, ".env"), http.StatusForbidden, "sensitive file type"},
		{"missing", filepath.Join(root, "none.go"), http.StatusNotFound, "file not found: none.go"},
		{"too large", filepath.Join(root, "big.go"), http.StatusRequestEntityTooLarge, "too large"},
		{"permission denied", filepath.Join(root, "noperm.go"), http.StatusInternalServerError, `"internal error"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == http.StatusInternalServerError && os.Geteuid() == 0 {
				t.Skip("root ignores file modes")
			}
			b, _ := json.Marshal(map[string]any{"path": tc.path, "start_line": 1, "end_line": 1})
			code, out, _ := wireCall(t, mux, "/tools/rag.snippet", string(b), "ws")
			if code != tc.want || !strings.Contains(out, tc.msg) {
				t.Fatalf("want %d with %q, got %d: %s", tc.want, tc.msg, code, out)
			}
			if strings.Contains(out, "/") {
				t.Fatalf("error body carries a path: %s", out)
			}
		})
	}
}
