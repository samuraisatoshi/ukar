package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// FileIndex reads the index file. A missing file is a snapshot with Exists false.
type FileIndex struct {
	Path string
}

// Index reads the file and gives its text and its version.
func (f FileIndex) Index(ctx context.Context) (ds.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return ds.Snapshot{}, err
	}
	raw, err := os.ReadFile(f.Path)
	switch {
	case err == nil:
		return ds.SnapshotOf(string(raw)), nil
	case errors.Is(err, os.ErrNotExist):
		return ds.Snapshot{}, nil
	}
	return ds.Snapshot{}, fmt.Errorf("memoryindex: read the index %s: %w", f.Path, err)
}

// FixedFolder gives one memory folder, whatever the workspace. The command uses it, because its caller names the folder.
type FixedFolder struct {
	Dir        string
	ArchiveDir string
}

// Folder returns the adapters of the folder. A folder that does not exist wraps ds.ErrNoMemory.
func (f FixedFolder) Folder(_ context.Context, _ string) (ds.Folder, error) {
	if f.Dir == "" {
		return ds.Folder{}, fmt.Errorf("%w: no folder was given", ds.ErrNoMemory)
	}
	if info, err := os.Stat(f.Dir); err != nil || !info.IsDir() {
		return ds.Folder{}, fmt.Errorf("%w: %s is not a folder", ds.ErrNoMemory, f.Dir)
	}
	index := filepath.Join(f.Dir, ds.IndexFile)
	return ds.Folder{
		Source: DirSource{Dir: f.Dir},
		Index:  FileIndex{Path: index},
		Sink:   FileSink{Path: index, ArchiveDir: f.ArchiveDir},
	}, nil
}
