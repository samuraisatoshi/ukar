//go:build unix

package fsconfine

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestOpenRegular_RefusesFIFOWithoutBlocking proves a FIFO is refused by its
// mode before any open (an open of a FIFO with no writer blocks).
func TestOpenRegular_RefusesFIFOWithoutBlocking(t *testing.T) {
	root := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Skipf("mkfifo not supported: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := OpenRegular([]string{root}, "pipe", MaxReadBytes, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Fatalf("FIFO: want ErrNotRegular, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OpenRegular blocked on a FIFO")
	}
}
