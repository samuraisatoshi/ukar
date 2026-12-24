// Package pathsafe confines a caller-supplied file path to a set of allowed
// filesystem roots — the directories of a workspace group (orchestrator +
// components, EP-FSGROUP-CORE, CD-FSGRP-C2). It is the single source of truth
// for filesystem path confinement, replacing the ad-hoc per-handler checks
// (vaulthttp.safeFMFor, datahttp.confineToRoot, gradle.safeFilePath) that were
// single-root and carried two defects: a base that was not normalised and a
// blind textual ".." reject applied before Clean.
package pathsafe

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var (
	// ErrNoRoots is returned when no non-empty root is supplied.
	ErrNoRoots = errors.New("pathsafe: no roots configured")
	// ErrEmptyPath is returned when filePath is empty.
	ErrEmptyPath = errors.New("pathsafe: file_path is required")
	// ErrOutsideGroup is returned when the path escapes every group root.
	ErrOutsideGroup = errors.New("pathsafe: path outside workspace group")
)

// ConfineToGroup resolves filePath to a safe absolute path contained within one
// of roots (the workspace group). The first non-empty root is the PRIMARY root:
// a relative filePath is anchored there; an absolute filePath is accepted when
// it lands inside ANY root. Roots are normalised with Abs+Clean so a
// non-canonical registered root still matches a logically-internal path.
//
// Containment is decided with filepath.Rel, not a textual prefix: a path escapes
// only when its relative form is "..", begins with ".."+separator, or is
// absolute. Thus "a/../b" that stays inside a root is allowed while "../x" is
// rejected — the "." handling is correct POST-Clean, without a blind ".." reject.
//
// Resolution is purely lexical: symlinks are NOT evaluated (same posture as the
// handlers this replaces). The returned path is Clean and absolute.
func ConfineToGroup(roots []string, filePath string) (string, error) {
	if strings.TrimSpace(filePath) == "" {
		return "", ErrEmptyPath
	}

	norm := make([]string, 0, len(roots))
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			return "", fmt.Errorf("pathsafe: normalise root %q: %w", r, err)
		}
		norm = append(norm, filepath.Clean(abs))
	}
	if len(norm) == 0 {
		return "", ErrNoRoots
	}

	var candidate string
	if filepath.IsAbs(filePath) {
		candidate = filepath.Clean(filePath)
	} else {
		// Anchor relative paths to the primary root, then Clean to resolve "..".
		candidate = filepath.Clean(filepath.Join(norm[0], filePath))
	}

	for _, root := range norm {
		if within(root, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrOutsideGroup, filePath)
}

// within reports whether abs is root itself or lies inside root, decided
// lexically via filepath.Rel (both arguments must already be Clean+absolute).
func within(root, abs string) bool {
	if abs == root {
		return true
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
