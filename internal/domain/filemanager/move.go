package filemanager

import (
	"fmt"
	"os"
	"path/filepath"
)

// FileMoveResult holds the outcome of a file move or rename.
type FileMoveResult struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Overwrite bool   `json:"overwrite"`
}

// MoveFile moves or renames from to to.
// If overwrite is false and to already exists, returns ErrFileExists.
// Parent directory of to is created automatically.
func MoveFile(from, to string, overwrite bool) (FileMoveResult, error) {
	if isBlocked(from) {
		return FileMoveResult{}, fmt.Errorf("moving '%s' is blocked: sensitive file type", filepath.Base(from))
	}
	if isBlocked(to) {
		return FileMoveResult{}, fmt.Errorf("moving to '%s' is blocked: sensitive file type", filepath.Base(to))
	}

	if _, err := os.Stat(from); err != nil {
		return FileMoveResult{}, fmt.Errorf("source not found: %s", from)
	}

	if !overwrite {
		if _, err := os.Stat(to); err == nil {
			return FileMoveResult{}, ErrFileExists
		}
	}

	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return FileMoveResult{}, fmt.Errorf("mkdir failed: %w", err)
	}

	if err := os.Rename(from, to); err != nil {
		return FileMoveResult{}, fmt.Errorf("move failed: %w", err)
	}

	return FileMoveResult{From: from, To: to, Overwrite: overwrite}, nil
}
