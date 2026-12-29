package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCmdDBConfigureAndBindWorkspace(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "env")
	bindPath := filepath.Join(dir, "local-bindings.yaml")

	origStdin := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.WriteString("postgres://neondb_owner:pw123@ep-test-pooler.us-east-2.aws.neon.tech:5432/neondb?sslmode=require\n")
	_ = w.Close()
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = origStdin })

	t.Setenv("TEST_NEON_DIRECT", "postgres://neondb_owner:pw123@ep-test.us-east-2.aws.neon.tech:5432/neondb?sslmode=require")
	code := cmdDB([]string{
		"configure",
		"--provider", "neon",
		"--dsn-stdin",
		"--direct-dsn-env", "TEST_NEON_DIRECT",
		"--env-file", envPath,
	})
	if code != 0 {
		t.Fatalf("db configure exit=%d, want 0", code)
	}
	raw, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "UKAR_PG_PROVIDER=neon") || !strings.Contains(string(raw), "UKAR_PG_DIRECT_DSN=") {
		t.Fatalf("unexpected env file:\n%s", string(raw))
	}

	bCode := cmdDB([]string{
		"bind-workspace",
		"--workspace", "UKAR",
		"--dir", "/opt/host-b/ukar",
		"--bindings-file", bindPath,
	})
	if bCode != 0 {
		t.Fatalf("db bind-workspace exit=%d, want 0", bCode)
	}
	bRaw, err := os.ReadFile(bindPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bRaw), "/opt/host-b/ukar") {
		t.Fatalf("unexpected bindings file:\n%s", string(bRaw))
	}

	// Reject remote sslmode=disable fail-closed.
	t.Setenv("BAD_REMOTE_DSN", "postgres://u:pw@remote.db:5432/db?sslmode=disable")
	badCode := cmdDB([]string{"configure", "--provider", "custom", "--dsn-env", "BAD_REMOTE_DSN", "--env-file", envPath})
	if badCode == 0 {
		t.Fatal("expected non-zero exit for remote sslmode=disable")
	}
}
