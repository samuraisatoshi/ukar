// Package chunker — file_index_registry.go
// FileIndexRegistry tracks which files have been indexed and when, enabling
// incremental delta re-indexing: only new or modified files are re-chunked.
package chunker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// fileRecord stores the index state for a single file.
type fileRecord struct {
	Mtime    time.Time `json:"mtime"`
	ChunkIDs []string  `json:"chunk_ids"`
}

// FileIndexRegistry persists a JSON manifest mapping file paths to their last
// known mtime and the chunk IDs produced from that file. It enables callers to:
//
//   - Skip files that have not changed since the last index run.
//   - Collect stale chunk IDs that must be deleted from the vector store when
//     a file is modified or removed.
//
// The registry is safe for concurrent reads but serialises writes via a mutex.
type FileIndexRegistry struct {
	mu       sync.RWMutex
	path     string
	manifest map[string]fileRecord
}

// NewFileIndexRegistry loads (or creates) a registry manifest at manifestPath.
// manifestPath is typically "<workspace-root>/.ukar/chunk-index.json".
func NewFileIndexRegistry(manifestPath string) (*FileIndexRegistry, error) {
	r := &FileIndexRegistry{
		path:     manifestPath,
		manifest: make(map[string]fileRecord),
	}
	if err := r.load(); err != nil {
		return nil, err
	}
	return r, nil
}

// IsStale returns true when the file at path is new or has a different mtime
// than the one recorded in the manifest. An error is returned if stat fails.
func (r *FileIndexRegistry) IsStale(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("file_index_registry: stat %s: %w", path, err)
	}

	r.mu.RLock()
	rec, ok := r.manifest[path]
	r.mu.RUnlock()

	if !ok {
		return true, nil
	}
	return !rec.Mtime.Equal(info.ModTime()), nil
}

// StaleChunkIDs returns the chunk IDs that were previously recorded for path.
// These IDs should be deleted from the vector store before re-indexing.
func (r *FileIndexRegistry) StaleChunkIDs(path string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rec, ok := r.manifest[path]
	if !ok {
		return nil
	}
	ids := make([]string, len(rec.ChunkIDs))
	copy(ids, rec.ChunkIDs)
	return ids
}

// Record updates the manifest entry for path with the current mtime and the
// chunk IDs produced from that file. Persists the manifest to disk.
func (r *FileIndexRegistry) Record(path string, chunkIDs []string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("file_index_registry: stat %s: %w", path, err)
	}

	ids := make([]string, len(chunkIDs))
	copy(ids, chunkIDs)

	r.mu.Lock()
	r.manifest[path] = fileRecord{Mtime: info.ModTime(), ChunkIDs: ids}
	r.mu.Unlock()

	return r.save()
}

// Remove deletes the manifest entry for path (called when a source file is
// deleted). Returns the stale chunk IDs that were recorded. Persists to disk.
func (r *FileIndexRegistry) Remove(path string) ([]string, error) {
	ids := r.StaleChunkIDs(path)

	r.mu.Lock()
	delete(r.manifest, path)
	r.mu.Unlock()

	return ids, r.save()
}

// load reads the manifest from disk. Missing file is not an error (first run).
func (r *FileIndexRegistry) load() error {
	data, err := os.ReadFile(r.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("file_index_registry: read %s: %w", r.path, err)
	}
	return json.Unmarshal(data, &r.manifest)
}

// save serialises the manifest to disk atomically (write-then-rename).
func (r *FileIndexRegistry) save() error {
	r.mu.RLock()
	data, err := json.Marshal(r.manifest)
	r.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("file_index_registry: marshal: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return fmt.Errorf("file_index_registry: mkdir: %w", err)
	}

	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("file_index_registry: write tmp: %w", err)
	}
	if err := os.Rename(tmp, r.path); err != nil {
		return fmt.Errorf("file_index_registry: rename: %w", err)
	}
	return nil
}
