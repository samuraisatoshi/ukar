//go:build unix

package raghttp

import (
	"net/http"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestSnippet_FIFORefusedWithoutBlocking: a FIFO gives 400 and the call does not hang.
func TestSnippet_FIFORefusedWithoutBlocking(t *testing.T) {
	mux, root := snippetBoundsMux(t)
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo not supported: %v", err)
	}
	type result struct {
		code int
		out  string
	}
	done := make(chan result, 1)
	go func() {
		code, out, _ := wireCall(t, mux, "/tools/rag.snippet", `{"path":"pipe","start_line":1,"end_line":1}`, "ws")
		done <- result{code, out}
	}()
	select {
	case r := <-done:
		if r.code != http.StatusBadRequest {
			t.Fatalf("FIFO: want 400, got %d: %s", r.code, r.out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("rag.snippet blocked on a FIFO")
	}
}
