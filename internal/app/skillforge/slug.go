package skillforgeapp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// nonSlugChars matches any run of characters that don't belong in a
// filesystem/command-name slug (kept to lowercase ascii alnum + hyphen).
var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

// maxSlugLen caps the derived slug length so a long candidate Title never
// produces an unwieldy filename.
const maxSlugLen = 60

// Slugify derives a filesystem- and command-name-safe slug from s: lowercased,
// non-alphanumeric runs collapsed to a single hyphen, leading/trailing
// hyphens trimmed, capped at maxSlugLen. Returns "skill-candidate" for an
// input that slugifies to nothing (e.g. a Title that is pure punctuation) so
// callers never end up joining an empty path segment.
func Slugify(s string) string {
	slug := nonSlugChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > maxSlugLen {
		slug = strings.Trim(slug[:maxSlugLen], "-")
	}
	if slug == "" {
		return "skill-candidate"
	}
	return slug
}

// resolveRepoRoot returns the UKAR repo root: REPO_ROOT when set (same
// convention as internal/infra/httpapi/workspace/worktree.go), falling back
// to the process's working directory, then "." as a last resort.
func resolveRepoRoot() string {
	if root := strings.TrimSpace(os.Getenv("REPO_ROOT")); root != "" {
		return root
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// pathExists reports whether path exists on disk (file or directory).
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeFileEnsureDir creates path's parent directory (if needed) and writes
// content to it. It NEVER checks for a pre-existing file first — callers that
// must not silently overwrite (i.e. PromotionService.Promote, for the live
// command paths) are responsible for calling pathExists beforehand.
func writeFileEnsureDir(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
