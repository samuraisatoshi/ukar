package filemanager

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileDeleteResult holds the outcome of a delete operation.
type FileDeleteResult struct {
	Path         string `json:"path"`
	Deleted      bool   `json:"deleted"`
	WasDirectory bool   `json:"was_directory"`
}

// DeleteFile removes the file or directory at absPath.
// If recursive is false and absPath is a non-empty directory, returns an error.
// Returns FileDeleteResult{Deleted: false} when path does not exist — idempotent.
func DeleteFile(absPath string, recursive bool) (FileDeleteResult, error) {
	if isBlocked(absPath) {
		return FileDeleteResult{}, fmt.Errorf("deleting '%s' is blocked: sensitive file type", filepath.Base(absPath))
	}

	base := os.Getenv("FILE_BASE_PATH")
	if base != "" {
		clean := filepath.Clean(absPath)
		if strings.Contains(clean, "..") || (!strings.HasPrefix(clean, base+string(filepath.Separator)) && clean != base) {
			return FileDeleteResult{}, fmt.Errorf("deleting '%s' is blocked: path outside FILE_BASE_PATH", absPath)
		}
	}

	stat, err := os.Stat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return FileDeleteResult{Path: absPath, Deleted: false}, nil
		}
		return FileDeleteResult{}, fmt.Errorf("stat failed: %w", err)
	}

	wasDir := stat.IsDir()

	if wasDir && !recursive {
		entries, err := os.ReadDir(absPath)
		if err != nil {
			return FileDeleteResult{}, fmt.Errorf("readdir failed: %w", err)
		}
		if len(entries) > 0 {
			return FileDeleteResult{}, fmt.Errorf("directory '%s' is not empty — use recursive:true to delete", absPath)
		}
	}

	if recursive {
		if err := os.RemoveAll(absPath); err != nil {
			return FileDeleteResult{}, fmt.Errorf("remove failed: %w", err)
		}
	} else {
		if err := os.Remove(absPath); err != nil {
			return FileDeleteResult{}, fmt.Errorf("remove failed: %w", err)
		}
	}

	return FileDeleteResult{Path: absPath, Deleted: true, WasDirectory: wasDir}, nil
}
