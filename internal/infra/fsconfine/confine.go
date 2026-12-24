// Package fsconfine confines a path to the group roots with symbolic links resolved, and opens os.Root
// for the operations that change the disk. Design: vault 12-Scope-Docs/CD-FSGRP-CONFINE-SYMLINK-ESCAPE.md.
package fsconfine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
)

var (
	// ErrEscapesRoot is returned when the real location of a path, after following links, is outside every group root.
	ErrEscapesRoot = errors.New("fsconfine: path leaves the workspace group through a link")
	// ErrCrossRoot is returned for a move whose two ends are in different group roots.
	ErrCrossRoot = errors.New("fsconfine: move between different group roots")
)

const maxLinkHops = 40

// Confined is os.Root opened on a real group root, with the name of a path relative to it. Every
// method of Root refuses a component that leaves the root, including a link that points outside.
type Confined struct {
	Root *os.Root
	Rel  string
}

// Close releases the root.
func (c *Confined) Close() error { return c.Root.Close() }

// Resolve confines p to the group roots by text (pathsafe.ConfineToGroup) and then follows links:
// the real location must lie inside the real path of one group root. It returns the caller's own path.
func Resolve(roots []string, p string) (string, error) {
	lexical, err := pathsafe.ConfineToGroup(roots, p)
	if err != nil {
		return "", err
	}
	if _, _, err := locate(roots, lexical); err != nil {
		return "", err
	}
	return lexical, nil
}

// Open opens os.Root on the real group root that holds the directory of p and returns it with p relative to it.
// The last component is not followed: a link there is the entry that Remove and Rename act on.
func Open(roots []string, p string) (*Confined, error) {
	lexical, err := pathsafe.ConfineToGroup(roots, p)
	if err != nil {
		return nil, err
	}
	realRoot, rel, err := locateEntry(roots, lexical)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(realRoot)
	if err != nil {
		return nil, fmt.Errorf("fsconfine: open root %s: %w", realRoot, err)
	}
	return &Confined{Root: root, Rel: rel}, nil
}

// OpenMove is Open for a move: both ends must be in the same group root, and the second end comes back
// relative to that root. A link as the last component of either end is the entry that is renamed or replaced.
// A move between two group roots is refused with ErrCrossRoot.
func OpenMove(roots []string, from, to string) (*Confined, string, error) {
	lexFrom, err := pathsafe.ConfineToGroup(roots, from)
	if err != nil {
		return nil, "", err
	}
	lexTo, err := pathsafe.ConfineToGroup(roots, to)
	if err != nil {
		return nil, "", err
	}
	rootFrom, relFrom, err := locateEntry(roots, lexFrom)
	if err != nil {
		return nil, "", err
	}
	rootTo, relTo, err := locateEntry(roots, lexTo)
	if err != nil {
		return nil, "", err
	}
	if rootFrom != rootTo {
		return nil, "", ErrCrossRoot
	}
	root, err := os.OpenRoot(rootFrom)
	if err != nil {
		return nil, "", fmt.Errorf("fsconfine: open root %s: %w", rootFrom, err)
	}
	return &Confined{Root: root, Rel: relFrom}, relTo, nil
}

// locate finds the real group root that contains the real location of p and p's name relative to it.
func locate(roots []string, p string) (realRoot, rel string, err error) {
	real, err := realPath(p, 0)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s", ErrEscapesRoot, p)
	}
	realRoot, rel, ok := containing(roots, real)
	if !ok {
		return "", "", fmt.Errorf("%w: %s", ErrEscapesRoot, p)
	}
	return realRoot, rel, nil
}

// locateEntry is locate for the entry that unlink and rename act on: the directory that holds p is
// resolved and the last component is kept as it is, so a link there is the entry itself and not the
// object it points to. A group root has no entry in itself, so it cannot be named this way.
func locateEntry(roots []string, p string) (realRoot, rel string, err error) {
	realParent, err := realPath(filepath.Dir(p), 0)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s", ErrEscapesRoot, p)
	}
	realRoot, relParent, ok := containing(roots, realParent)
	if !ok {
		return "", "", fmt.Errorf("%w: %s", ErrEscapesRoot, p)
	}
	return realRoot, filepath.Join(relParent, filepath.Base(p)), nil
}

// containing returns the real group root that holds the real path real and real relative to it.
func containing(roots []string, real string) (realRoot, rel string, ok bool) {
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		abs, aerr := filepath.Abs(r)
		if aerr != nil {
			continue
		}
		// realPath also resolves a root that is not created yet (a first vault), through its nearest existing parent.
		rr, rerr := realPath(abs, 0)
		if rerr != nil {
			continue
		}
		if within(rr, real) {
			rel, relErr := filepath.Rel(rr, real)
			if relErr != nil {
				continue
			}
			return rr, rel, true
		}
	}
	return "", "", false
}

// realPath returns p with every link followed, also when p does not exist yet (the nearest existing
// parent is resolved) and also for a dangling link (its target is followed by hand).
func realPath(p string, hops int) (string, error) {
	if hops > maxLinkHops {
		return "", errors.New("fsconfine: too many links")
	}
	var rest []string
	cur := p
	for {
		fi, err := os.Lstat(cur)
		if err == nil {
			resolved, rerr := resolveExisting(cur, fi, hops)
			if rerr != nil {
				return "", rerr
			}
			cur = resolved
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
	return filepath.Join(append([]string{cur}, rest...)...), nil
}

// resolveExisting follows the links of a path that exists as a directory entry.
func resolveExisting(cur string, fi fs.FileInfo, hops int) (string, error) {
	real, err := filepath.EvalSymlinks(cur)
	if err == nil {
		return real, nil
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return "", err
	}
	// A dangling link: follow its target by hand so a create through it is judged where it would land.
	target, rerr := os.Readlink(cur)
	if rerr != nil {
		return "", rerr
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(cur), target)
	}
	return realPath(target, hops+1)
}

// within reports whether abs is root or lies inside it, decided with filepath.Rel on Clean absolute paths.
func within(root, abs string) bool {
	if abs == root {
		return true
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
