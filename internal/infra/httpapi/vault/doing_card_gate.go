package vaulthttp

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DoingCardChecker verifies whether a workspace has at least one card in doing
// before code files are mutated via file.* HTTP/MCP endpoints (ADR-018).
type DoingCardChecker interface {
	HasDoingCard(ctx context.Context, workspaceID string) (bool, error)
}

var governanceExemptPrefixes = []string{
	".ukar/",
	"docs/",
	"spec/",
	"obsidian-vault/",
	"vault/",
}

var governanceExemptTopFiles = map[string]bool{
	"agents.md":       true,
	"claude.md":       true,
	"readme.md":       true,
	"changelog.md":    true,
	"contributing.md": true,
}

func isGovernanceOrVaultWritePath(absPath string, roots []string) bool {
	cleanAbs := filepath.Clean(absPath)
	insideWorkspace := false
	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		rel, err := filepath.Rel(cleanRoot, cleanAbs)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		insideWorkspace = true
		slash := filepath.ToSlash(rel)
		low := strings.ToLower(slash)
		if governanceExemptTopFiles[low] {
			return true
		}
		for _, pref := range governanceExemptPrefixes {
			if strings.HasPrefix(low, pref) {
				return true
			}
		}
	}
	if insideWorkspace {
		return false
	}
	tmpDir := filepath.Clean(os.TempDir())
	return tmpDir != "" && strings.HasPrefix(cleanAbs, tmpDir+string(filepath.Separator))
}

func (h *FileManagerWriteHandlers) checkDoingCardGate(w http.ResponseWriter, r *http.Request, absPaths ...string) bool {
	if h.doingChecker == nil {
		return true
	}
	roots := h.rootsForW(r)
	needsGate := false
	for _, p := range absPaths {
		if !isGovernanceOrVaultWritePath(p, roots) {
			needsGate = true
			break
		}
	}
	if !needsGate {
		return true
	}
	wsID := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	if wsID == "" {
		httputil.WriteError(w, http.StatusForbidden, "card gate blocked: X-Ukar-Workspace header is required for code writes")
		return false
	}
	ok, err := h.doingChecker.HasDoingCard(r.Context(), wsID)
	if err != nil || !ok {
		httputil.WriteError(w, http.StatusForbidden, "card gate blocked: workspace has no card in doing; move a card to doing before editing code")
		return false
	}
	return true
}
