package memoryindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

func fixedNow() time.Time { return time.Date(2026, 12, 1, 15, 4, 5, 0, time.UTC) }

func sinkFor(t *testing.T) (FileSink, string, string) {
	t.Helper()
	dir := t.TempDir()
	idx := filepath.Join(dir, "memory", ds.IndexFile)
	if err := os.MkdirAll(filepath.Dir(idx), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "memory-archive")
	return FileSink{Path: idx, ArchiveDir: archive, Now: fixedNow}, idx, archive
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s should not exist: %v", path, err)
	}
}

// noTemp checks that no temporary file made by the sink is left next to the index.
func noTemp(t *testing.T, idx string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(filepath.Dir(idx), filepath.Base(idx)+".*.tmp"))
	if err != nil || len(left) != 0 {
		t.Fatalf("temporary files left: %v (error %v)", left, err)
	}
}

func TestReplaceBacksUpTheOldIndexThenWritesTheNewOne(t *testing.T) {
	s, idx, archive := sinkFor(t)
	put(t, idx, "old index")
	rec, err := s.Replace(context.Background(), "new index\n", ds.Sum("old index"))
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(archive, "2026-12-01", "MEMORY-150405.md")
	if read(t, idx) != "new index\n" || read(t, rec.BackupPath) != "old index" || rec.BackupPath != wantPath {
		t.Fatalf("index %q, backup at %s: want the new text, the old text, and %s", read(t, idx), rec.BackupPath, wantPath)
	}
	if rec.BackupSHA256 != ds.Sum("old index") || rec.NewSHA256 != ds.Sum("new index\n") || rec.Bytes != len("new index\n") {
		t.Fatalf("receipt = %+v: the checksums or the size are wrong", rec)
	}
	if got := ds.Sum(read(t, rec.BackupPath)); got != rec.BackupSHA256 {
		t.Fatalf("the backup on disk has SHA-256 %s, the receipt says %s", got, rec.BackupSHA256)
	}
}

func TestReplaceLeavesNoTemporaryFile(t *testing.T) {
	s, idx, _ := sinkFor(t)
	put(t, idx, "old")
	if _, err := s.Replace(context.Background(), "new", ds.Sum("old")); err != nil {
		t.Fatal(err)
	}
	noTemp(t, idx)
}

func TestReplaceNeverOverwritesABackup(t *testing.T) {
	s, idx, archive := sinkFor(t)
	put(t, idx, "old")
	backup := filepath.Join(archive, "2026-12-01", "MEMORY-150405.md")
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, backup, "first backup")
	_, err := s.Replace(context.Background(), "new", ds.Sum("old"))
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("error = %v, want a refusal that says the backup exists", err)
	}
	if read(t, idx) != "old" || read(t, backup) != "first backup" {
		t.Fatalf("index %q, backup %q: a refusal must change nothing", read(t, idx), read(t, backup))
	}
}

func TestReplaceWithNoOldIndexWritesWithoutABackup(t *testing.T) {
	s, idx, archive := sinkFor(t)
	rec, err := s.Replace(context.Background(), "first index", "")
	if err != nil || read(t, idx) != "first index" || rec.BackupPath != "" || rec.BackupSHA256 != "" {
		t.Fatalf("receipt = %+v, error = %v", rec, err)
	}
	gone(t, archive)
}

func TestReplaceRefusesWhenTheIndexChangedAfterThePlan(t *testing.T) {
	s, idx, archive := sinkFor(t)
	put(t, idx, "old")
	planned := ds.Sum("old")
	put(t, idx, "old, and a line that Claude Code appended")
	_, err := s.Replace(context.Background(), "new", planned)
	if !errors.Is(err, ds.ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if read(t, idx) != "old, and a line that Claude Code appended" {
		t.Fatalf("the index changed: %q", read(t, idx))
	}
	gone(t, archive) // a refused write makes no backup
	noTemp(t, idx)
}

func TestReplaceRefusesWhenTheIndexAppearedAfterThePlan(t *testing.T) {
	s, idx, _ := sinkFor(t)
	put(t, idx, "a file that the plan did not see")
	if _, err := s.Replace(context.Background(), "new", ""); !errors.Is(err, ds.ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if read(t, idx) != "a file that the plan did not see" {
		t.Fatal("the index changed")
	}
}

func TestReplaceRefusesWhenTheIndexWasDeletedAfterThePlan(t *testing.T) {
	s, idx, _ := sinkFor(t)
	if _, err := s.Replace(context.Background(), "new", ds.Sum("old")); !errors.Is(err, ds.ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	gone(t, idx)
}

func TestReplaceChecksTheVersionAgainRightBeforeTheRename(t *testing.T) {
	s, idx, _ := sinkFor(t)
	put(t, idx, "old")
	// The clock runs after the first check and before the second: another writer changes the file in that window.
	s.Now = func() time.Time {
		put(t, idx, "written by another process")
		return fixedNow()
	}
	_, err := s.Replace(context.Background(), "new", ds.Sum("old"))
	if !errors.Is(err, ds.ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if read(t, idx) != "written by another process" {
		t.Fatalf("the index = %q: the write of the other process was lost", read(t, idx))
	}
	noTemp(t, idx)
}

// The rename is the last step. When it fails, the old index stays, no temporary file is left, and only the backup exists.
func TestReplaceRenameFailureKeepsTheOldIndexLeavesOnlyTheBackupAndNoTemporaryFile(t *testing.T) {
	s, idx, archive := sinkFor(t)
	put(t, idx, "old index")
	boom := errors.New("rename refused")
	var moved, onto string
	s.Rename = func(oldpath, newpath string) error {
		moved, onto = oldpath, newpath
		if read(t, oldpath) != "new index" { // the new text is in the temporary file when the rename runs
			t.Errorf("the temporary file holds %q, want the new index", read(t, oldpath))
		}
		return boom
	}
	rec, err := s.Replace(context.Background(), "new index", ds.Sum("old index"))
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "replace") || rec != (ds.Receipt{}) {
		t.Fatalf("receipt = %+v, error = %v: want the cause wrapped with context and an empty receipt", rec, err)
	}
	if onto != idx || !strings.HasPrefix(filepath.Base(moved), filepath.Base(idx)+".") || !strings.HasSuffix(moved, ".tmp") {
		t.Fatalf("the rename moved %s onto %s", moved, onto)
	}
	if read(t, idx) != "old index" {
		t.Fatalf("the index = %q, want the old index", read(t, idx))
	}
	noTemp(t, idx)
	backups, _ := filepath.Glob(filepath.Join(archive, "*", "MEMORY-*.md"))
	if len(backups) != 1 || ds.Sum(read(t, backups[0])) != ds.Sum("old index") {
		t.Fatalf("backups = %v: want one backup with the SHA-256 of the old index", backups)
	}
}

func TestReplaceWriteFailureKeepsTheOldIndex(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a folder that nobody can write is not possible for root")
	}
	s, idx, _ := sinkFor(t)
	put(t, idx, "old")
	dir := filepath.Dir(idx)
	if err := os.Chmod(dir, 0o500); err != nil { // the temporary file cannot be created here
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := s.Replace(context.Background(), "new", ds.Sum("old"))
	if err == nil || !strings.Contains(err.Error(), "create a temporary file") {
		t.Fatalf("error = %v, want an error about the temporary file", err)
	}
	if read(t, idx) != "old" {
		t.Fatalf("the index = %q, want the old text", read(t, idx))
	}
}

func TestReplaceUsesAnOwnTemporaryFileForEachCall(t *testing.T) {
	s, idx, _ := sinkFor(t)
	put(t, idx, "old")
	// A file with the name that the old code shared between all calls must stay as it is.
	other := idx + ".tmp"
	put(t, other, "the temporary file of another writer")
	if _, err := s.Replace(context.Background(), "new", ds.Sum("old")); err != nil {
		t.Fatal(err)
	}
	if read(t, other) != "the temporary file of another writer" || read(t, idx) != "new" {
		t.Fatalf("index %q, other file %q: a call must touch only its own temporary file", read(t, idx), read(t, other))
	}
}

func TestReplaceNeedsPathsAndALiveContext(t *testing.T) {
	if _, err := (FileSink{}).Replace(context.Background(), "x", ""); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no paths: error = %v, want ErrInvalid", err)
	}
	s, _, _ := sinkFor(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Replace(ctx, "x", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: error = %v", err)
	}
}

func TestReplaceUsesTheClockOfTheSinkOrTheSystem(t *testing.T) {
	s, idx, archive := sinkFor(t)
	put(t, idx, "old")
	s.Now = nil
	rec, err := s.Replace(context.Background(), "new", ds.Sum("old"))
	if err != nil || !strings.HasPrefix(rec.BackupPath, archive+string(os.PathSeparator)) {
		t.Fatalf("receipt = %+v, error = %v: want a backup under the archive folder", rec, err)
	}
}

func TestReplaceUnreadableIndexIsAnError(t *testing.T) {
	s, idx, _ := sinkFor(t)
	if err := os.Mkdir(idx, 0o755); err != nil { // a folder where the file should be
		t.Fatal(err)
	}
	if _, err := s.Replace(context.Background(), "new", ""); err == nil || !strings.Contains(err.Error(), "read the old index") {
		t.Fatalf("error = %v, want an error that says it could not read the old index", err)
	}
}
