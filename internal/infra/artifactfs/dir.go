// Package artifactfs is the file-system BlobStore for internal/app/artifact.
// Layout: <root>/<id>.txt (payload), <root>/<id>.json (metadata, written last), <root>/quarantine/.
package artifactfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
)

const (
	textExt       = ".txt"
	metaExt       = ".json"
	tmpPrefix     = ".tmp-"
	quarantineDir = "quarantine"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Dir stores artifacts as files under one private directory.
type Dir struct {
	root     string
	logger   *slog.Logger
	statTime func(name string, info fs.FileInfo) time.Time
}

var _ artifact.BlobStore = (*Dir)(nil)

// Option tunes a Dir.
type Option func(*Dir)

// WithStatTime replaces the file time used for the orphan grace (default: mtime), so tests share one clock.
func WithStatTime(f func(name string, info fs.FileInfo) time.Time) Option {
	return func(d *Dir) { d.statTime = f }
}

// New creates root with mode 0700 (tightening an existing directory) and returns the store.
func New(root string, logger *slog.Logger, opts ...Option) (*Dir, error) {
	if root == "" {
		return nil, errors.New("artifactfs: root directory is empty")
	}
	if logger == nil {
		return nil, errors.New("artifactfs: logger is required")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("artifactfs: create %s: %w", root, err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return nil, fmt.Errorf("artifactfs: chmod %s: %w", root, err)
	}
	d := &Dir{root: root, logger: logger, statTime: func(_ string, info fs.FileInfo) time.Time { return info.ModTime() }}
	for _, o := range opts {
		o(d)
	}
	return d, nil
}

func (d *Dir) path(id, ext string) string { return filepath.Join(d.root, id+ext) }

// writeAtomic writes data to a 0600 temp file and renames it into place.
func (d *Dir) writeAtomic(dst string, data []byte) error {
	f, err := os.CreateTemp(d.root, tmpPrefix+"*")
	if err != nil {
		return fmt.Errorf("artifactfs: temp file: %w", err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, dst)
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("artifactfs: write %s: %w", filepath.Base(dst), werr)
	}
	return nil
}

// Write stores the text, then the metadata; a failed metadata write removes the text.
func (d *Dir) Write(meta artifact.Meta, text string) error {
	if err := d.writeAtomic(d.path(meta.ID, textExt), []byte(text)); err != nil {
		return err
	}
	b, err := json.Marshal(meta)
	if err != nil {
		_ = os.Remove(d.path(meta.ID, textExt))
		return fmt.Errorf("artifactfs: encode meta %s: %w", meta.ID, err)
	}
	if err := d.writeAtomic(d.path(meta.ID, metaExt), b); err != nil {
		_ = os.Remove(d.path(meta.ID, textExt))
		return err
	}
	return nil
}

// ReadText returns the payload or artifact.ErrBlobNotFound.
func (d *Dir) ReadText(id string) (string, error) {
	b, err := os.ReadFile(d.path(id, textExt))
	if errors.Is(err, fs.ErrNotExist) {
		return "", artifact.ErrBlobNotFound
	}
	if err != nil {
		return "", fmt.Errorf("artifactfs: read text %s: %w", id, err)
	}
	return string(b), nil
}

// List returns every readable metadata file; an unreadable or corrupt one is quarantined and skipped.
func (d *Dir) List() ([]artifact.Meta, error) {
	entries, err := os.ReadDir(d.root)
	if err != nil {
		return nil, fmt.Errorf("artifactfs: list %s: %w", d.root, err)
	}
	out := make([]artifact.Meta, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, metaExt) {
			continue
		}
		m, reason := d.readMeta(name)
		if reason != "" {
			d.quarantine(name, reason)
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

// readMeta returns a reason (never file content) when the metadata cannot be used.
func (d *Dir) readMeta(name string) (artifact.Meta, string) {
	b, err := os.ReadFile(filepath.Join(d.root, name))
	if err != nil {
		return artifact.Meta{}, "unreadable"
	}
	var m artifact.Meta
	if json.Unmarshal(b, &m) != nil {
		return artifact.Meta{}, "invalid json"
	}
	if m.ID+metaExt != name || !idPattern.MatchString(m.ID) {
		return artifact.Meta{}, "id does not match the file name"
	}
	return m, ""
}

// quarantine moves a bad metadata file aside and logs only its name and the reason.
func (d *Dir) quarantine(name, reason string) {
	if err := d.moveToQuarantine(name); err != nil {
		d.logger.Error("artifact metadata skipped; quarantine move failed", "file", name, "reason", reason, "err", err)
		return
	}
	d.logger.Warn("artifact metadata quarantined", "file", name, "reason", reason)
}

func (d *Dir) moveToQuarantine(name string) error {
	qdir := filepath.Join(d.root, quarantineDir)
	if err := os.MkdirAll(qdir, 0o700); err != nil {
		return fmt.Errorf("artifactfs: create quarantine: %w", err)
	}
	err := os.Rename(filepath.Join(d.root, name), filepath.Join(qdir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("artifactfs: quarantine %s: %w", name, err)
	}
	return nil
}

// Quarantine moves the metadata and the payload of id aside (a payload that failed verification).
func (d *Dir) Quarantine(id, reason string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("artifactfs: quarantine: %q is not an artifact id", id)
	}
	for _, ext := range []string{metaExt, textExt} {
		if err := d.moveToQuarantine(id + ext); err != nil {
			return err
		}
	}
	d.logger.Warn("artifact payload quarantined", "file", id+textExt, "reason", reason)
	return nil
}

// Orphans lists temp files and payload files whose metadata is absent.
func (d *Dir) Orphans() ([]artifact.Orphan, error) {
	entries, err := os.ReadDir(d.root)
	if err != nil {
		return nil, fmt.Errorf("artifactfs: list %s: %w", d.root, err)
	}
	var out []artifact.Orphan
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !d.isOrphan(name) {
			continue
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("artifactfs: stat %s: %w", name, err)
		}
		out = append(out, artifact.Orphan{Name: name, Size: info.Size(), Modified: d.statTime(name, info)})
	}
	return out, nil
}

func (d *Dir) isOrphan(name string) bool {
	if strings.HasPrefix(name, tmpPrefix) {
		return true
	}
	id := strings.TrimSuffix(name, textExt)
	if id == name || !idPattern.MatchString(id) {
		return false
	}
	_, err := os.Stat(d.path(id, metaExt))
	return errors.Is(err, fs.ErrNotExist)
}

// DeleteOrphan removes one orphan by bare file name; a non-orphan name is refused.
func (d *Dir) DeleteOrphan(name string) error {
	if name != filepath.Base(name) || !d.isOrphan(name) {
		return fmt.Errorf("artifactfs: %q is not an orphan file", name)
	}
	if err := os.Remove(filepath.Join(d.root, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("artifactfs: delete orphan %s: %w", name, err)
	}
	return nil
}

// Delete removes the metadata first, then the text; absent files are not an error.
func (d *Dir) Delete(id string) error {
	for _, ext := range []string{metaExt, textExt} {
		if err := os.Remove(d.path(id, ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("artifactfs: delete %s%s: %w", id, ext, err)
		}
	}
	return nil
}
