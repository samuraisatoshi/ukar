package secsurfaceinfra

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanDir(t *testing.T) {
	dir := t.TempDir()
	commit := strings.Repeat("a", 40)
	if err := os.MkdirAll(filepath.Join(dir, "WS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "WS", commit+".json"), []byte(`{"commit":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewScanDir(dir)
	ctx := context.Background()
	b, found, err := s.Get(ctx, "WS", commit)
	if err != nil || !found || string(b) != `{"commit":"x"}` {
		t.Fatalf("get: %q %v %v", b, found, err)
	}
	if _, found, err := s.Get(ctx, "WS", strings.Repeat("b", 40)); err != nil || found {
		t.Errorf("absent: %v %v", found, err)
	}
	for _, bad := range [][2]string{{"../x", commit}, {"..", commit}, {"WS", "HEAD"}, {"WS", "aaaa"}, {"W/S", commit}} {
		if _, _, err := s.Get(ctx, bad[0], bad[1]); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
