package filemanager

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IsSensitive reports whether absPath is a file type the file tools never read.
func IsSensitive(absPath string) bool { return isBlocked(absPath) }

// ContentHash is the file revision: the first 12 hex chars (48 bits) of sha256 of its bytes.
// Enough to detect a change (if_hash, cursors); it is NOT a security boundary.
func ContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12]
}

// ReadLines reads the file once and returns its lines (split on \n, as ReadFile
// counts them) and its ContentHash. Sensitive files are blocked.
func ReadLines(absPath string) ([]string, string, error) {
	if isBlocked(absPath) {
		return nil, "", fmt.Errorf("reading '%s' is blocked: sensitive file type", filepath.Base(absPath))
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, "", fmt.Errorf("file not found: %s", absPath)
	}
	return strings.Split(string(data), "\n"), ContentHash(data), nil
}

// Fingerprint returns the ContentHash and line count of the file at call time.
func Fingerprint(absPath string) (string, int, error) {
	lines, hash, err := ReadLines(absPath)
	if err != nil {
		return "", 0, err
	}
	return hash, len(lines), nil
}

// ReadSectionHashed is ReadSection plus the ContentHash of the same bytes.
func ReadSectionHashed(absPath, heading string) (FileReadSectionResult, string, error) {
	if !strings.HasSuffix(absPath, ".md") {
		return FileReadSectionResult{}, "", fmt.Errorf("file-read-section only supports .md files")
	}
	if isBlocked(absPath) {
		return FileReadSectionResult{}, "", fmt.Errorf("reading '%s' is blocked", filepath.Base(absPath))
	}
	lines, hash, err := ReadLines(absPath)
	if err != nil {
		return FileReadSectionResult{}, "", err
	}
	res, err := sectionFromLines(absPath, heading, lines)
	return res, hash, err
}
