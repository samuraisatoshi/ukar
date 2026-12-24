package raghttp

// rag.snippet confines the legacy path parameter to the workspace roots, with links
// resolved, and refuses sensitive files (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnippet_PathConfinedToWorkspaceRoots(t *testing.T) {
	t.Setenv("FILE_BASE_PATH", "")
	root, outside := t.TempDir(), t.TempDir()
	write := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "a.go"), "l1\nl2\n")
	write(filepath.Join(root, ".env"), "SECRET=x\n")
	write(filepath.Join(outside, "secret.go"), "outside\n")
	if err := os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "innocent.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.go"), filepath.Join(root, "link.go")); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	NewRAGSnippetHandlers().WithGroupRoots(wireRoots{roots: []string{root}}).Register(mux)

	cases := []struct {
		name, path, ws string
		want           int
		msg            string
	}{
		{"normal file", filepath.Join(root, "a.go"), "ws", http.StatusOK, "l1"},
		{"relative normal file", "a.go", "ws", http.StatusOK, "l1"},
		{"outside root", filepath.Join(outside, "secret.go"), "ws", http.StatusBadRequest, "outside the workspace roots"},
		{"traversal", filepath.Join(root, "..", filepath.Base(outside), "secret.go"), "ws", http.StatusBadRequest, "outside the workspace roots"},
		{"relative traversal", "../" + filepath.Base(outside) + "/secret.go", "ws", http.StatusBadRequest, "outside the workspace roots"},
		{"symlink escape", filepath.Join(root, "link.go"), "ws", http.StatusBadRequest, "outside the workspace roots"},
		{"sensitive file", filepath.Join(root, ".env"), "ws", http.StatusForbidden, "blocked: sensitive file type"},
		{"link to sensitive file", filepath.Join(root, "innocent.txt"), "ws", http.StatusForbidden, "blocked: sensitive file type"},
		{"system file", "/etc/hosts", "ws", http.StatusBadRequest, "outside the workspace roots"},
		{"no workspace", filepath.Join(root, "a.go"), "", http.StatusBadRequest, "X-Ukar-Workspace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"path": tc.path, "start_line": 1, "end_line": 1})
			code, out, _ := wireCall(t, mux, "/tools/rag.snippet", string(body), tc.ws)
			if code != tc.want || !strings.Contains(out, tc.msg) {
				t.Fatalf("want %d with %q, got %d: %s", tc.want, tc.msg, code, out)
			}
			if strings.Contains(out, "outside\\n") || strings.Contains(out, "SECRET") {
				t.Fatalf("refused read leaked content: %s", out)
			}
		})
	}
}
