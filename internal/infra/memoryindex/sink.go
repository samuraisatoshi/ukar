package memoryindex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// FileSink replaces the index file. It refuses when the index on disk is not the version that the plan used.
// Before it writes, it copies the old file to a dated file of ArchiveDir and checks the SHA-256 of the copy.
// It never overwrites a backup, and it deletes nothing.
type FileSink struct {
	Path       string
	ArchiveDir string
	Now        func() time.Time
	// Rename moves the new file over the index. It is os.Rename when nil. A test sets it to make the rename fail.
	Rename func(oldpath, newpath string) error
}

// Replace checks the version, backs up the old index, then writes the new one with a temporary file and a rename.
// A failure before the rename leaves the old index as it was, and no temporary file.
func (s FileSink) Replace(ctx context.Context, text, expectedSHA256 string) (ds.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return ds.Receipt{}, err
	}
	if s.Path == "" || s.ArchiveDir == "" {
		return ds.Receipt{}, fmt.Errorf("%w: the sink needs the index path and the archive folder", ds.ErrInvalid)
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	rec := ds.Receipt{NewSHA256: ds.Sum(text), Bytes: len(text)}
	old, exists, err := s.read()
	if err != nil {
		return ds.Receipt{}, err
	}
	if err := versionCheck(old, exists, expectedSHA256); err != nil {
		return ds.Receipt{}, err
	}
	if exists {
		backup, err := s.backup(old, now())
		if err != nil {
			return ds.Receipt{}, err
		}
		rec.BackupPath, rec.BackupSHA256 = backup, ds.Sum(string(old))
	}
	tmp, err := writeTemp(filepath.Dir(s.Path), filepath.Base(s.Path), text)
	if err != nil {
		return ds.Receipt{}, err
	}
	// A second check right before the rename shortens the window for a writer that is not this one.
	cur, curExists, err := s.read()
	if err == nil {
		err = versionCheck(cur, curExists, expectedSHA256)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return ds.Receipt{}, err
	}
	rename := s.Rename
	if rename == nil {
		rename = os.Rename
	}
	if err := rename(tmp, s.Path); err != nil {
		_ = os.Remove(tmp)
		return ds.Receipt{}, fmt.Errorf("memoryindex: replace %s: %w", s.Path, err)
	}
	return rec, nil
}

func (s FileSink) read() (data []byte, exists bool, err error) {
	raw, err := os.ReadFile(s.Path)
	switch {
	case err == nil:
		return raw, true, nil
	case errors.Is(err, os.ErrNotExist):
		return nil, false, nil // there is no old index: nothing to back up
	}
	return nil, false, fmt.Errorf("memoryindex: read the old index %s: %w", s.Path, err)
}

// versionCheck compares the version on disk with the version of the plan. A missing file has the version of an empty text: none.
func versionCheck(old []byte, exists bool, expected string) error {
	have := ""
	if exists {
		have = ds.Sum(string(old))
	}
	if have != expected {
		return fmt.Errorf("%w: the index on disk has version %s and the plan used %s", ds.ErrConflict, short(have), short(expected))
	}
	return nil
}

func short(sum string) string {
	if sum == "" {
		return "none"
	}
	return sum[:12]
}

// writeTemp writes the text to a new file that only this call uses, in the folder of the index, so that the rename stays on one disk.
// A name shared by all calls would let a second writer cut the file that a first writer is about to rename.
func writeTemp(dir, base, text string) (string, error) {
	f, err := os.CreateTemp(dir, base+".*.tmp")
	if err != nil {
		return "", fmt.Errorf("memoryindex: create a temporary file in %s: %w", dir, err)
	}
	name := f.Name()
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("memoryindex: write %s: %w", name, err)
	}
	return name, nil
}

// backup writes the old index to ArchiveDir/<date>/<name>-<time>.<ext> and checks that the copy has the same SHA-256.
func (s FileSink) backup(old []byte, at time.Time) (string, error) {
	dir := filepath.Join(s.ArchiveDir, at.Format("2006-01-02"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("memoryindex: create the archive folder %s: %w", dir, err)
	}
	base := filepath.Base(s.Path)
	ext := filepath.Ext(base)
	path := filepath.Join(dir, fmt.Sprintf("%s-%s%s", strings.TrimSuffix(base, ext), at.Format("150405"), ext))
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("memoryindex: the backup %s already exists: it is not overwritten, and the index is not replaced", path)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		return "", fmt.Errorf("memoryindex: write the backup %s: %w", path, err)
	}
	back, err := os.ReadFile(path)
	if err != nil || ds.Sum(string(back)) != ds.Sum(string(old)) {
		return "", fmt.Errorf("memoryindex: the backup %s does not match the old index: the index is not replaced", path)
	}
	return path, nil
}
