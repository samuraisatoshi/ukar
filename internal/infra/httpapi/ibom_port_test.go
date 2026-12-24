package httpapi

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureSlog sends the default slog output to a buffer for the test.
func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// A missing manifest is normal and quiet. An unreadable one is logged (CD-SEC-UI-ROUTES-TOKEN-BYPASS-T04).
func TestParseFirstMatchLogsOnlyAnUnexpectedOpenError(t *testing.T) {
	dir := t.TempDir()
	buf := captureSlog(t)
	if p := parseFirstMatch(filepath.Join(dir, "missing.yaml"), portRe); p != nil || buf.Len() != 0 {
		t.Fatalf("missing file: got %v and log %q, want nil and no log", p, buf.String())
	}

	locked := filepath.Join(dir, "locked.yaml")
	if err := os.WriteFile(locked, []byte("port: 8080\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(locked); err == nil {
		f.Close()
		t.Skip("the test user can read a 0o000 file (root)")
	}
	if p := parseFirstMatch(locked, portRe); p != nil {
		t.Fatalf("unreadable file: got %v, want nil", *p)
	}
	if !strings.Contains(buf.String(), "cannot read the manifest port") || !strings.Contains(buf.String(), locked) {
		t.Fatalf("unreadable file must be logged, got %q", buf.String())
	}
}
