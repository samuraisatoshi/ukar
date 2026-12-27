package portability

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// ValidateRelativePath rejects empty, absolute, backslash, NUL, and traversal paths.
func ValidateRelativePath(rel string) error {
	if rel == "" {
		return fmt.Errorf("%w: empty relative path", ErrPathTraversal)
	}
	if strings.ContainsRune(rel, 0) {
		return fmt.Errorf("%w: NUL byte in path %q", ErrPathTraversal, rel)
	}
	if strings.ContainsRune(rel, '\\') {
		return fmt.Errorf("%w: backslash in path %q", ErrPathTraversal, rel)
	}
	if strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: absolute path %q", ErrPathTraversal, rel)
	}
	if len(rel) >= 2 && rel[1] == ':' {
		return fmt.Errorf("%w: drive-prefixed path %q", ErrPathTraversal, rel)
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: parent traversal in path %q", ErrPathTraversal, rel)
		}
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("%w: invalid cleaned path %q", ErrPathTraversal, rel)
	}
	return nil
}

// ConfineJoin joins root and a validated relative path, ensuring the target stays inside root.
func ConfineJoin(root, rel string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: empty root directory", ErrPathTraversal)
	}
	if err := ValidateRelativePath(rel); err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("%w: resolve root: %v", ErrPathTraversal, err)
	}
	target := filepath.Join(absRoot, filepath.FromSlash(path.Clean(rel)))
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("%w: resolve target: %v", ErrPathTraversal, err)
	}
	sep := string(filepath.Separator)
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+sep) {
		return "", fmt.Errorf("%w: target %q escapes root %q", ErrPathTraversal, absTarget, absRoot)
	}
	return absTarget, nil
}

