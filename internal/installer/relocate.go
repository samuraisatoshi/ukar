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

// IsValidBundleRoot reports whether dir holds a self-contained UKAR package
// (a bin directory and config/mcp.json.template).
func IsValidBundleRoot(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	binInfo, err := os.Stat(filepath.Join(dir, "bin"))
	if err != nil || !binInfo.IsDir() {
		return false
	}
	tplInfo, err := os.Stat(filepath.Join(dir, "config", "mcp.json.template"))
	return err == nil && !tplInfo.IsDir()
}

// ResolveBundleRoot finds the root directory of a UKAR bundle from the running
// executable path. It resolves symlinks first (Homebrew links bin/ukar-install
// into libexec/bin/ukar-install), checks the parent of bin/, and falls back to
// checking a sibling libexec/ directory inside a Homebrew keg.
func ResolveBundleRoot(execPath string) string {
	resolved := execPath
	if eval, err := filepath.EvalSymlinks(execPath); err == nil && eval != "" {
		resolved = eval
	}
	parent := filepath.Dir(filepath.Dir(resolved))
	for _, cand := range []string{
		parent,
		filepath.Join(parent, "libexec"),
		filepath.Join(parent, "libexec", "ukar"),
		filepath.Join(filepath.Dir(parent), "libexec", "ukar"),
	} {
		if IsValidBundleRoot(cand) {
			return cand
		}
	}
	return parent
}

// IsPackageManagerManaged reports whether dir resides inside a directory
// managed by a system package manager (Homebrew, Linuxbrew, Nix, Scoop, WinGet,
// Conda, Mamba, Micromamba, or Pixi).
// Installers must never offer to delete such source directories.
func IsPackageManagerManaged(dir string) bool {
	if cp := strings.TrimSpace(os.Getenv("CONDA_PREFIX")); cp != "" && isSameOrInside(dir, cp) {
		return true
	}
	norm := strings.ReplaceAll(filepath.ToSlash(dir), "\\", "/")
	lower := strings.ToLower(norm)
	for _, marker := range []string{
		"/cellar/",
		"/homebrew/",
		"/linuxbrew/",
		"/nix/store/",
		"/scoop/",
		"/winget/",
		"/conda/",
		"/miniconda",
		"/anaconda",
		"/miniforge",
		"/mambaforge",
		"/micromamba",
		"/.pixi/",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// IsBareSystemPrefix reports whether dir is a common system prefix that must
// never be copied wholesale when a bundle marker is missing.
func IsBareSystemPrefix(dir string) bool {
	clean := filepath.ToSlash(filepath.Clean(dir))
	switch strings.ToLower(clean) {
	case "/", "/usr", "/usr/local", "/opt", "/opt/homebrew", "/home" + "/linuxbrew/.linuxbrew":
		return true
	}
	return false
}

// copyDirOverwrite recursively copies src into dst, preserving each file's
// mode with the owner-write bit enabled so read-only package-manager bundles
// (for example Homebrew Cellar files with 0444/0555) can be upgraded in place.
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
		if st, statErr := os.Stat(target); statErr == nil && st.Mode()&0200 == 0 {
			_ = os.Chmod(target, st.Mode()|0200)
		}
		mode := info.Mode() | 0200
		return os.WriteFile(target, data, mode)
	})
}
