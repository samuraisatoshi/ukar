package installer

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// CanonicalInstallDir returns ~/.ukar/install — the one permanent location
// every UKAR install lives in by default, regardless of where the package
// was extracted and run from (CD-INSTALLER-RELOCATE-CANONICAL-DIR). Callers
// that honor an explicit --ukar-dir override pass that instead as
// RelocateInstall's destDir — the override replaces this default, it never
// skips relocation itself.
func CanonicalInstallDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ukarDirName, "install"), nil
}

// RelocateInstall copies everything from sourceDir into destDir, unless
// sourceDir already is (or is inside) destDir. This is what makes a run
// from an arbitrary extraction location (Downloads, Desktop, a USB drive —
// whatever the user happened to unzip into) end up anchored somewhere that
// outlives that location, instead of silently wiring every hook/MCP
// config/env var to a folder that gets cleaned up later. It is also what
// makes re-running the installer from a freshly downloaded, freshly
// extracted update a no-op copy followed by a normal overwrite — not a
// second, divergent install.
//
// Returns whether a copy actually happened — callers use that to decide
// whether to offer removing sourceDir (never remove it without asking, and
// relocated=false is also the signal that there is nothing to remove).
func RelocateInstall(sourceDir, destDir string) (relocated bool, err error) {
	srcAbs, err := filepath.Abs(sourceDir)
	if err != nil {
		return false, fmt.Errorf("resolve source dir: %w", err)
	}
	destAbs, err := filepath.Abs(destDir)
	if err != nil {
		return false, fmt.Errorf("resolve dest dir: %w", err)
	}
	if isSameOrInside(srcAbs, destAbs) {
		return false, nil
	}
	if err := os.MkdirAll(destAbs, 0755); err != nil {
		return false, fmt.Errorf("create %s: %w", destAbs, err)
	}
	if err := copyDirOverwrite(srcAbs, destAbs); err != nil {
		return false, fmt.Errorf("copy %s to %s: %w", srcAbs, destAbs, err)
	}
	return true, nil
}

// isSameOrInside reports whether path equals base or is nested under it.
func isSameOrInside(path, base string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

// copyDirOverwrite recursively copies src into dst, preserving each file's
// mode (including the executable bit binaries need). Existing files at the
// destination are overwritten — this is the mechanism an update-reinstall
// relies on to bring bin/scripts/config/mcp up to date.
func copyDirOverwrite(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
}
