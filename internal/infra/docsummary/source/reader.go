// Package source is the SourceReader adapter for workspace files.
// An injected path jail keeps every path inside the workspace roots.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// MaxSourceBytes is the largest file that the reader accepts.
const MaxSourceBytes = 1 << 20

// ErrOutsideWorkspace is wrapped by the error for a path that the jail refuses.
// It is the domain error, so errors.Is works through both names.
var ErrOutsideWorkspace = ds.ErrOutsideWorkspace

// RootsProvider gives the workspace roots: the workspace root first, then the external paths.
type RootsProvider interface {
	Roots(ctx context.Context) ([]string, error)
}

// ConfineFunc is the path jail: it gives the checked path of a request inside the roots, or an error.
// The composition root passes fsconfine.Resolve, so this package imports no infra package.
type ConfineFunc func(roots []string, path string) (string, error)

// Reader is the SourceReader adapter for the files of the workspace.
type Reader struct {
	roots   RootsProvider
	confine ConfineFunc
}

var _ ds.SourceReader = (*Reader)(nil)

// NewReader builds a Reader on a roots provider and a path jail. A nil argument wraps ds.ErrInvalid.
func NewReader(roots RootsProvider, confine ConfineFunc) (*Reader, error) {
	if roots == nil {
		return nil, fmt.Errorf("docsummary source: the roots provider is nil: %w", ds.ErrInvalid)
	}
	if confine == nil {
		return nil, fmt.Errorf("docsummary source: the confine function is nil: %w", ds.ErrInvalid)
	}
	return &Reader{roots: roots, confine: confine}, nil
}

// Read resolves a path or a ref:file: ref to a Source. The jail checks the path before any read of the content.
// The ref names the real path after the links are followed.
func (r *Reader) Read(ctx context.Context, target string) (ds.Source, error) {
	if err := ctx.Err(); err != nil {
		return ds.Source{}, err
	}
	reqPath, err := parseTarget(target)
	if err != nil {
		return ds.Source{}, err
	}
	roots, err := r.workspaceRoots(ctx)
	if err != nil {
		return ds.Source{}, err
	}
	confined, err := r.confine(roots, reqPath)
	if err != nil {
		return ds.Source{}, fmt.Errorf("%w: %q: %w", ErrOutsideWorkspace, reqPath, err)
	}
	if !filepath.IsAbs(confined) { // a relative path would be read against the working directory
		return ds.Source{}, fmt.Errorf("docsummary source: the jail gave the relative path %q for %q: %w", confined, reqPath, ds.ErrInvalid)
	}
	full, err := filepath.EvalSymlinks(confined)
	if errors.Is(err, fs.ErrNotExist) {
		return ds.Source{}, fmt.Errorf("docsummary source: read %q: %w", reqPath, ds.ErrSourceNotFound)
	}
	if err != nil {
		return ds.Source{}, fmt.Errorf("docsummary source: resolve %q: %w", reqPath, err)
	}
	text, err := readText(full, reqPath)
	if err != nil {
		return ds.Source{}, err
	}
	shown, err := shownPath(roots[0], full)
	if err != nil {
		return ds.Source{}, err
	}
	src, err := ds.NewSource(refPrefix+fileKind+":"+shown, shown, ds.KindOfPath(full), text)
	if err != nil {
		return ds.Source{}, fmt.Errorf("docsummary source: build the source of %q: %w", reqPath, err)
	}
	return src, nil
}

// workspaceRoots asks the provider for the roots. Each root must be an absolute path.
func (r *Reader) workspaceRoots(ctx context.Context) ([]string, error) {
	paths, err := r.roots.Roots(ctx)
	if err != nil {
		return nil, fmt.Errorf("docsummary source: get the workspace roots: %w", err)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("docsummary source: the provider gave no workspace root: %w", ds.ErrInvalid)
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("docsummary source: the root %q is not an absolute path: %w", p, ds.ErrInvalid)
		}
	}
	return paths, nil
}

// relIn gives the path of p below base. It is false when p is outside base.
func relIn(base, p string) (string, bool) {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// readText reads a regular file of at most MaxSourceBytes that holds valid UTF-8.
func readText(full, reqPath string) (string, error) {
	info, err := os.Stat(full)
	if err != nil {
		return "", fmt.Errorf("docsummary source: stat %q: %w", reqPath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("docsummary source: %q is a directory, it needs a file", reqPath)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("docsummary source: %q is not a regular file", reqPath)
	}
	if info.Size() > MaxSourceBytes {
		return "", fmt.Errorf("docsummary source: %q has %d bytes, the limit is %d bytes", reqPath, info.Size(), MaxSourceBytes)
	}
	f, err := os.Open(full)
	if err != nil {
		return "", fmt.Errorf("docsummary source: open %q: %w", reqPath, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSourceBytes+1))
	if err != nil {
		return "", fmt.Errorf("docsummary source: read %q: %w", reqPath, err)
	}
	if len(data) > MaxSourceBytes {
		return "", fmt.Errorf("docsummary source: %q has more than %d bytes, the limit is %d bytes", reqPath, MaxSourceBytes, MaxSourceBytes)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("docsummary source: %q is not valid UTF-8", reqPath)
	}
	return string(data), nil
}

// shownPath is the path below the real first root, or the absolute real path in another root. It uses forward slashes.
func shownPath(firstRoot, full string) (string, error) {
	res, err := filepath.EvalSymlinks(firstRoot)
	if err != nil {
		return "", fmt.Errorf("docsummary source: resolve the root %q: %w", firstRoot, err)
	}
	if rel, ok := relIn(res, full); ok {
		return filepath.ToSlash(rel), nil
	}
	return filepath.ToSlash(full), nil
}
