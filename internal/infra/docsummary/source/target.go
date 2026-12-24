package source

import (
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const (
	refPrefix = "ref:"
	fileKind  = "file"
)

// parseTarget gives the file path of a target. A plain string is a path.
// A ref:file: ref is the path after the prefix. Any other ref is an error.
func parseTarget(target string) (string, error) {
	if !strings.HasPrefix(target, refPrefix) {
		return checkPath(target, target)
	}
	kind, body, _ := strings.Cut(strings.TrimPrefix(target, refPrefix), ":")
	if kind != fileKind {
		return "", fmt.Errorf("docsummary source: the ref kind %q is not supported in the first delivery, only ref:file: is: %q", kind, target)
	}
	if strings.Contains(body, "#") {
		return "", fmt.Errorf("docsummary source: the ref %q has a line range, a range is not supported in the first delivery", target)
	}
	return checkPath(body, target)
}

// checkPath refuses an empty path and a path with a NUL character.
func checkPath(p, target string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("docsummary source: the target %q has no path: %w", target, ds.ErrInvalid)
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("docsummary source: the target %q has a NUL character: %w", target, ds.ErrInvalid)
	}
	return p, nil
}
