package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type migrateScanReq struct {
	WorkspaceDir string `json:"workspace_dir"`
}

type migrateFinding struct {
	Type   string `json:"type"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Detail string `json:"detail"`
}

type migrateScanResp struct {
	Findings []migrateFinding `json:"findings"`
}

// handleMigrateScan walks a workspace and surfaces undeclared env vars, gcloud
// IAM calls, and Pub/Sub references that suggest undeclared infrastructure.
func (h *DeployHandlers) handleMigrateScan(w http.ResponseWriter, r *http.Request) {
	var req migrateScanReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	findings, err := scanWorkspace(req.WorkspaceDir)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, migrateScanResp{Findings: findings})
}

// scanWorkspace walks .go / .ts / .py / .sh files and detects migration risks.
func scanWorkspace(root string) ([]migrateFinding, error) {
	var findings []migrateFinding
	scannableExts := map[string]bool{".go": true, ".ts": true, ".py": true, ".sh": true, ".bash": true}

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable paths
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !scannableExts[filepath.Ext(path)] {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		ff, err := scanFile(path, rel)
		if err == nil {
			findings = append(findings, ff...)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("migrate-scan: walk %q: %w", root, err)
	}
	if findings == nil {
		findings = []migrateFinding{}
	}
	return findings, nil
}

var migratePatterns = []struct {
	ftype   string
	keyword string
}{
	{"undeclared-env-var", "os.Getenv("},
	{"undeclared-env-var", "process.env."},
	{"undeclared-env-var", "os.environ["},
	{"undeclared-env-var", "os.environ.get("},
	{"gcloud-iam", "gcloud iam"},
	{"gcloud-iam", "google.cloud.iam"},
	{"pubsub-ref", "pubsub."},
	{"pubsub-ref", "google.cloud.pubsub"},
	{"pubsub-ref", "PubSub("},
}

func scanFile(path, rel string) ([]migrateFinding, error) {
	f, err := os.Open(path) //nolint:gosec // path comes from WalkDir
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var findings []migrateFinding
	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Text()
		for _, p := range migratePatterns {
			if strings.Contains(line, p.keyword) {
				findings = append(findings, migrateFinding{
					Type:   p.ftype,
					File:   rel,
					Line:   lineNo,
					Detail: strings.TrimSpace(line),
				})
				break // one finding per line
			}
		}
	}
	return findings, scanner.Err()
}
