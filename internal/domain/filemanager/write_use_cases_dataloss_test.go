package filemanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAppendSection_UnreadableFileNotClobbered is the regression guard for
// CD-FILE-APPEND-SECTION-DATALOSS: a ReadFile failure (that is NOT
// os.IsNotExist) must abort with an error, NEVER fall through to the create
// branch and overwrite the file with only the new section. Simulated with a
// write-only (unreadable) file — the pre-fix code swallowed the read error,
// saw empty text, and clobbered "keep me".
func TestAppendSection_UnreadableFileNotClobbered(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based read failure is meaningless as root")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(p, []byte("# Original\n\nkeep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o200); err != nil { // write-only: read fails, write still allowed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })

	if _, err := AppendSection(p, "New", "body"); err == nil {
		t.Fatal("expected a read error; the pre-fix bug swallowed it and clobbered the file")
	}

	_ = os.Chmod(p, 0o644)
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), "keep me") {
		t.Fatalf("original content was clobbered: %q", string(got))
	}
}

func TestAddHeading_UnreadableFileNotClobbered(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based read failure is meaningless as root")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(p, []byte("# Original\n\nkeep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })

	if err := AddHeading(p, "New", 2, "body"); err == nil {
		t.Fatal("expected a read error; must not clobber")
	}
	_ = os.Chmod(p, 0o644)
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), "keep me") {
		t.Fatalf("original content was clobbered: %q", string(got))
	}
}

// TestAppendSection_CreatesWhenMissing confirms the happy create path is
// unchanged: appending a section to a non-existent file still creates it
// (os.IsNotExist is NOT treated as an error).
func TestAppendSection_CreatesWhenMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "new.md")
	res, err := AppendSection(p, "Heading", "body text")
	if err != nil {
		t.Fatalf("append to a missing file should create it, got: %v", err)
	}
	if !res.Created {
		t.Errorf("Created should be true for a newly created file")
	}
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), "## Heading") || !strings.Contains(string(got), "body text") {
		t.Fatalf("new file missing the appended section: %q", string(got))
	}
}

func TestAddHeading_CreatesWhenMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "new.md")
	if err := AddHeading(p, "Heading", 2, "body"); err != nil {
		t.Fatalf("add-heading to a missing file should create it, got: %v", err)
	}
	got, _ := os.ReadFile(p)
	if !strings.Contains(string(got), "## Heading") {
		t.Fatalf("new file missing the heading: %q", string(got))
	}
}
