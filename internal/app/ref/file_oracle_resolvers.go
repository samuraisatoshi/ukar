package ref

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// FileReader reads lines from..to (1-based; from 0 and to 0 mean the whole file) of a
// file confined to the workspace roots, keeping each "\n". The read stops at to.
type FileReader interface {
	ReadLines(ctx context.Context, workspaceID, path string, from, to int) ([]string, error)
}

// FileResolver serves ref:file:<path> and ref:file:<path>#L<a>-<b>.
type FileResolver struct{ files FileReader }

// NewFileResolver builds the file resolver over a confined reader.
func NewFileResolver(files FileReader) *FileResolver { return &FileResolver{files: files} }

// Kind returns "file".
func (r *FileResolver) Kind() string { return "file" }

var fileRangeRe = regexp.MustCompile(`^(.+)#L(\d+)-(\d+)$`)

// Read pages the file, or only lines a..b of it; offset is 0-based inside that range.
func (r *FileResolver) Read(ctx context.Context, scope Scope, id string, offset, limit int) (Chunk, error) {
	path, from, to := id, 0, 0
	if m := fileRangeRe.FindStringSubmatch(id); m != nil {
		path = m[1]
		from, _ = strconv.Atoi(m[2])
		to, _ = strconv.Atoi(m[3])
		if from < 1 || to < from {
			return Chunk{}, fmt.Errorf("%w: file ref %q has an invalid line range", ErrBadRef, filepath.Base(id))
		}
	}
	if path == "" {
		return Chunk{}, fmt.Errorf("%w: file ref has no path", ErrBadRef)
	}
	lines, err := r.files.ReadLines(ctx, scope.WorkspaceID, path, from, to)
	if err != nil {
		return Chunk{}, fmt.Errorf("ref:file %s: %w", filepath.Base(path), err)
	}
	if from > 0 && len(lines) == 0 {
		return Chunk{}, fmt.Errorf("%w: file ref %q starts after the end of the file", ErrBadRef, filepath.Base(id))
	}
	return PageSplit(lines, offset, limit)
}

// OracleResolver serves ref:oracle:<chunkId> from the oracle store.
type OracleResolver struct {
	get    vector.OracleGetter
	textOf func(vector.Match) string
}

// NewOracleResolver builds the resolver; textOf extracts the chunk text a stored row holds.
func NewOracleResolver(get vector.OracleGetter, textOf func(vector.Match) string) *OracleResolver {
	return &OracleResolver{get: get, textOf: textOf}
}

// Kind returns "oracle".
func (r *OracleResolver) Kind() string { return "oracle" }

// Read pages the text of one oracle chunk. Oracle guides are global: scope is not used.
func (r *OracleResolver) Read(ctx context.Context, _ Scope, id string, offset, limit int) (Chunk, error) {
	if id == "" {
		return Chunk{}, fmt.Errorf("%w: oracle ref has no chunk id", ErrBadRef)
	}
	m, found, err := r.get.GetOracle(ctx, id)
	if err != nil {
		return Chunk{}, fmt.Errorf("ref:oracle %s: %w", id, err)
	}
	if !found {
		return Chunk{}, fmt.Errorf("%w: oracle chunk %q not found", ErrUnknownRef, id)
	}
	return PageLines(r.textOf(m), offset, limit)
}
