package secsurfaceinfra

// scan_dir.go — the Snyk result files of the security surface gate (CD-SECSURF-EVALUATOR).
// Layout: <dir>/<workspace>/<commit>.json. The reader never runs a scan and never writes.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

var (
	safeWorkspace = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	fullCommit    = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

// maxScanFile is the largest scan file that the reader accepts.
const maxScanFile = 8 << 20

// ScanDir reads scan files from a folder.
type ScanDir struct{ dir string }

// NewScanDir returns a reader of dir.
func NewScanDir(dir string) *ScanDir { return &ScanDir{dir: dir} }

// DefaultScanDir is UKAR_SECSURF_SCAN_DIR, or $HOME/.ukar/secsurf/scans.
func DefaultScanDir() (string, error) {
	if d := os.Getenv("UKAR_SECSURF_SCAN_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("scan dir: resolve home: %w", err)
	}
	return filepath.Join(home, ".ukar", "secsurf", "scans"), nil
}

// Get reads <dir>/<workspace>/<commit>.json. found is false when the file does not exist.
func (s *ScanDir) Get(_ context.Context, workspaceID, commit string) ([]byte, bool, error) {
	if !safeWorkspace.MatchString(workspaceID) || workspaceID == "." || workspaceID == ".." {
		return nil, false, fmt.Errorf("scan dir: invalid workspace id %q", workspaceID)
	}
	if !fullCommit.MatchString(commit) {
		return nil, false, fmt.Errorf("scan dir: %q is not a full commit id", commit)
	}
	p := filepath.Join(s.dir, workspaceID, commit+".json")
	info, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("scan dir: stat %s: %w", p, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxScanFile {
		return nil, false, fmt.Errorf("scan dir: %s is not a regular file under %d bytes", p, maxScanFile)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false, fmt.Errorf("scan dir: read %s: %w", p, err)
	}
	return b, true, nil
}
