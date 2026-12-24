package fsconfine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnvScratchRoots names the env var that sets the scratch roots of the file tools.
// Design: vault 11-Domain-Reference/CD-FILES-SCRATCH-ROOTS-spec.md.
const EnvScratchRoots = "UKAR_FILES_SCRATCH_ROOTS"

const scratchOff = "off"

// ScratchRoots returns the folders outside the workspace group that the file tools reach with no registration.
// env is the value of EnvScratchRoots and tempDir is os.TempDir(): see the spec for the three modes.
func ScratchRoots(env, tempDir string) ([]string, error) {
	spec := strings.TrimSpace(env)
	if strings.EqualFold(spec, scratchOff) {
		return nil, nil
	}
	if spec == "" {
		return expandRoots(defaultScratchRoots(tempDir)), nil
	}
	listed, err := parseScratchList(spec)
	if err != nil {
		return nil, err
	}
	return expandRoots(listed), nil
}

// defaultScratchRoots keeps the default folders that exist. A missing folder is not a root.
func defaultScratchRoots(tempDir string) []string {
	var out []string
	for _, p := range []string{"/tmp", "/private/tmp", tempDir} {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

// parseScratchList splits a comma list. A relative entry or a list with no entry is an error.
func parseScratchList(spec string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(spec, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("fsconfine: %s entry %q is not an absolute path", EnvScratchRoots, p)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("fsconfine: %s has no entry: use a list of absolute paths or the value %q", EnvScratchRoots, scratchOff)
	}
	return out, nil
}

// expandRoots cleans each path and adds its real path when a link makes the two differ. It drops duplicates.
// Both names stay because the text check of pathsafe runs before the link check.
func expandRoots(paths []string) []string {
	seen := make(map[string]bool, len(paths)*2)
	out := make([]string, 0, len(paths)*2)
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range paths {
		clean := filepath.Clean(p)
		add(clean)
		if real, err := filepath.EvalSymlinks(clean); err == nil {
			add(real)
		}
	}
	return out
}
