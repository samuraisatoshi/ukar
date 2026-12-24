package memoryindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

func TestFileIndexReadsTheTextAndItsVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), ds.IndexFile)
	put(t, path, "- [a](a.md) — hook\n")
	snap, err := FileIndex{Path: path}.Index(context.Background())
	if err != nil || !snap.Exists || snap.Text != "- [a](a.md) — hook\n" || snap.SHA256 != ds.Sum(snap.Text) {
		t.Fatalf("snapshot = %+v, error = %v", snap, err)
	}
}

func TestFileIndexMissingFileIsASnapshotThatDoesNotExist(t *testing.T) {
	snap, err := FileIndex{Path: filepath.Join(t.TempDir(), ds.IndexFile)}.Index(context.Background())
	if err != nil || snap.Exists || snap.Text != "" || snap.SHA256 != "" {
		t.Fatalf("snapshot = %+v, error = %v: a missing index is not an error", snap, err)
	}
}

func TestFileIndexUnreadableFileAndCancelledContextAreErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := (FileIndex{Path: dir}).Index(context.Background()); err == nil {
		t.Fatal("a folder where the file should be must be an error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (FileIndex{Path: filepath.Join(dir, ds.IndexFile)}).Index(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestFixedFolderGivesAdaptersThatShareTheIndexPath(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "memory-archive")
	folder, err := FixedFolder{Dir: dir, ArchiveDir: archive}.Folder(context.Background(), "ANY")
	if err != nil {
		t.Fatal(err)
	}
	idx := filepath.Join(dir, ds.IndexFile)
	if src, ok := folder.Source.(DirSource); !ok || src.Dir != dir {
		t.Fatalf("source = %#v", folder.Source)
	}
	if fi, ok := folder.Index.(FileIndex); !ok || fi.Path != idx {
		t.Fatalf("index = %#v", folder.Index)
	}
	if sink, ok := folder.Sink.(FileSink); !ok || sink.Path != idx || sink.ArchiveDir != archive {
		t.Fatalf("sink = %#v", folder.Sink)
	}
}

func TestFixedFolderMissingOrEmptyFolderIsErrNoMemory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"empty": "", "missing": filepath.Join(t.TempDir(), "none"), "a file": file} {
		if _, err := (FixedFolder{Dir: dir}).Folder(context.Background(), "ANY"); !errors.Is(err, ds.ErrNoMemory) {
			t.Errorf("%s: error = %v, want ErrNoMemory", name, err)
		}
	}
}
