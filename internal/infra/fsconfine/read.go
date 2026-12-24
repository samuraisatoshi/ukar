package fsconfine

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Errors of OpenRegular; callers map them to HTTP statuses.
var (
	ErrOutsideRoots = errors.New("fsconfine: path is outside the workspace roots")
	ErrSensitive    = errors.New("fsconfine: sensitive file type")
	ErrNotRegular   = errors.New("fsconfine: not a regular file")
	ErrTooLarge     = errors.New("fsconfine: file is too large")
)

// MaxReadBytes is the largest file a confined read opens (8 MiB).
const MaxReadBytes int64 = 8 << 20

// OpenRegular opens p for reading through os.Root on the group root that holds it.
// Links are followed only inside that root; the type is checked before and after the open.
// Error texts carry only the base name of p, never a resolved or root path.
func OpenRegular(roots []string, p string, maxBytes int64, sensitive func(string) bool) (*os.File, error) {
	base := filepath.Base(p)
	if strings.IndexByte(p, 0) >= 0 {
		return nil, fmt.Errorf("%w: the path has a NUL byte", ErrOutsideRoots)
	}
	c, err := Open(roots, p)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrOutsideRoots, base)
	}
	defer c.Close()
	name, fi, err := followInRoot(c.Root, c.Rel)
	if err != nil {
		return nil, err
	}
	if sensitive != nil && (sensitive(p) || sensitive(filepath.Join(c.Root.Name(), name))) {
		return nil, fmt.Errorf("%w: reading '%s' is blocked", ErrSensitive, base)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is a %s", ErrNotRegular, base, fi.Mode().Type())
	}
	if fi.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %s has %d bytes, the limit is %d", ErrTooLarge, base, fi.Size(), maxBytes)
	}
	f, err := c.Root.OpenFile(name, openReadFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", base, err)
	}
	ofi, err := f.Stat()
	if err != nil || !ofi.Mode().IsRegular() || !os.SameFile(fi, ofi) || ofi.Size() > maxBytes {
		f.Close()
		return nil, fmt.Errorf("%w: %s changed while it was opened", ErrNotRegular, base)
	}
	return f, nil
}

// followInRoot resolves the links of the last component inside root, hop by hop.
// It returns the final name relative to root and its Lstat info.
func followInRoot(root *os.Root, rel string) (string, os.FileInfo, error) {
	cur := rel
	for hop := 0; hop <= maxLinkHops; hop++ {
		fi, err := root.Lstat(cur)
		if err != nil {
			return "", nil, err
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			return cur, fi, nil
		}
		target, err := root.Readlink(cur)
		if err != nil {
			return "", nil, fmt.Errorf("read link %s: %w", cur, err)
		}
		if cur, err = linkTarget(root.Name(), cur, target); err != nil {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("%w: too many links", ErrOutsideRoots)
}

// linkTarget maps a link target to a name relative to rootDir, or refuses it.
func linkTarget(rootDir, linkName, target string) (string, error) {
	next := filepath.Join(filepath.Dir(linkName), target)
	if filepath.IsAbs(target) {
		dir := filepath.Dir(target)
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		rel, err := filepath.Rel(rootDir, filepath.Join(dir, filepath.Base(target)))
		if err != nil {
			return "", fmt.Errorf("%w: link %s points outside", ErrOutsideRoots, linkName)
		}
		next = rel
	}
	next = filepath.Clean(next)
	if next == ".." || strings.HasPrefix(next, ".."+string(filepath.Separator)) || filepath.IsAbs(next) {
		return "", fmt.Errorf("%w: link %s points outside", ErrOutsideRoots, linkName)
	}
	return next, nil
}

// ReadLineRange reads lines from..to (1-based, inclusive; to <= 0 is to the end)
// and stops at to. Lines keep their "\n"; eof reports that the file end was reached.
func ReadLineRange(r io.Reader, from, to int) (lines []string, eof bool, err error) {
	br := bufio.NewReader(r)
	for n := 1; to <= 0 || n <= to; n++ {
		line, rerr := br.ReadString('\n')
		if n >= from && line != "" {
			lines = append(lines, line)
		}
		if rerr == io.EOF {
			return lines, true, nil
		}
		if rerr != nil {
			return nil, false, fmt.Errorf("read line %d: %w", n, rerr)
		}
	}
	return lines, false, nil
}
