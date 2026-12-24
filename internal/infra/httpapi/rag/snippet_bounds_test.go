package raghttp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// snippetBoundsMux serves rag.snippet over one root with a normal, a 9 MiB and a dir entry.
func snippetBoundsMux(t *testing.T) (*http.ServeMux, string) {
	t.Helper()
	t.Setenv("FILE_BASE_PATH", "")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("l1\nl2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "big.go"), make([]byte, 9<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(wireRoots{roots: []string{root}}).Register(mux)
	return mux, root
}

func TestSnippet_BoundedRead(t *testing.T) {
	mux, root := snippetBoundsMux(t)
	cases := []struct {
		name, path string
		start, end int
		want       int
		msg        string
	}{
		{"normal file", "a.go", 1, 2, http.StatusOK, `"text":"l2"`},
		{"huge range on a small file", "a.go", 1, 999999999, http.StatusOK, `"text":"l1"`},
		{"9 MiB file", "big.go", 1, 1, http.StatusRequestEntityTooLarge, "too large"},
		{"directory", "dir", 1, 1, http.StatusBadRequest, "not a regular file"},
		{"NUL byte", "a.go\x00.txt", 1, 1, http.StatusBadRequest, "outside the workspace roots"},
		{"absolute outside", "/etc/hosts", 1, 1, http.StatusBadRequest, "outside the workspace roots"},
		{"dot-dot", filepath.Join(root, "..", "x.go"), 1, 1, http.StatusBadRequest, "outside the workspace roots"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"path": tc.path, "start_line": tc.start, "end_line": tc.end})
			code, out, _ := wireCall(t, mux, "/tools/rag.snippet", string(body), "ws")
			if code != tc.want || !strings.Contains(out, tc.msg) {
				t.Fatalf("want %d with %q, got %d: %s", tc.want, tc.msg, code, out)
			}
		})
	}
}
