package vaulthttp

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The brief read names the first line of the next page, so an agent never computes it;
// the last page has no next. Walking the pages with next reads every line once.
func TestBriefRead_NextWalksEveryLineOnce(t *testing.T) {
	root := wireFixture(t)
	mux := wireMux(t, root)
	var src strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&src, "line %d\n", i)
	}
	abs := filepath.Join(root, "pages.txt")
	if err := os.WriteFile(abs, []byte(src.String()), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	offset, pages, covered := 1, 0, 0
	for ; pages < 10; pages++ {
		code, out, m := callJSON(t, mux, "/tools/file.read", map[string]any{"path": abs, "format": "brief", "offset": offset})
		if code != http.StatusOK {
			t.Fatalf("status %d: %s", code, out)
		}
		start, end, total := int(m["start"].(float64)), int(m["end"].(float64)), int(m["total"].(float64))
		if start != offset {
			t.Fatalf("page starts at %d, want %d: %s", start, offset, out)
		}
		covered += end - start + 1
		next, hasNext := m["next"].(float64)
		if end >= total {
			if hasNext {
				t.Fatalf("the last page must not carry next: %s", out)
			}
			pages++
			break
		}
		if !hasNext || int(next) != end+1 {
			t.Fatalf("page %d-%d of %d must carry next=%d: %s", start, end, total, end+1, out)
		}
		offset = int(next)
	}
	if pages < 3 {
		t.Fatalf("expected at least 3 pages for 300 lines, got %d", pages)
	}
	if covered < 300 {
		t.Fatalf("pages cover %d lines, want at least 300", covered)
	}
}
