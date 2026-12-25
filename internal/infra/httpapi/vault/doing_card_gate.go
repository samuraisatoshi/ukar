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
// before code files are mutated via file.* or structured format endpoints (ADR-018).
type DoingCardChecker interface {
	HasDoingCard(ctx context.Context, workspaceID string) (bool, error)
}

var docExemptPrefixes = []string{
	"docs/",
	"spec/",
	"obsidian-vault/",
	"vault/",
}

var docExemptExts = map[string]bool{
	".md":    true,
	".mdx":   true,
	".txt":   true,
	".rst":   true,
	".adoc":  true,
	".spock": true,
	".tla":   true,
	".cfg":   true,
	".png":   true,
	".svg":   true,
	".jpg":   true,
	".jpeg":  true,
	".webp":  true,
	".pdf":   true,
}

var ukarConfigExts = map[string]bool{
	".json": true,
	".yaml": true,
	".yml":  true,
	".md":   true,
	".txt":  true,
	".toml": true,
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
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		insideWorkspace = true
		slash := filepath.ToSlash(rel)
		low := strings.ToLower(slash)
		if governanceExemptTopFiles[low] {
			return true
		}
		ext := strings.ToLower(filepath.Ext(low))
		if strings.HasPrefix(low, ".ukar/") && ukarConfigExts[ext] {
			return true
		}
		for _, pref := range docExemptPrefixes {
			if strings.HasPrefix(low, pref) && docExemptExts[ext] {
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
	return enforceDoingCardGate(w, r, h.doingChecker, h.rootsForW(r), absPaths...)
}

func enforceDoingCardGate(w http.ResponseWriter, r *http.Request, checker DoingCardChecker, roots []string, absPaths ...string) bool {
	if checker == nil {
		return true
	}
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
	ok, err := checker.HasDoingCard(r.Context(), wsID)
	if err != nil || !ok {
		httputil.WriteError(w, http.StatusForbidden, "card gate blocked: workspace has no card in doing; move a card to doing before editing code")
		return false
	}
	return true
}

func resolveFormatRoots(r *http.Request, basePath string, wsResolver WorkspaceRootResolver, groupResolver GroupRootsResolver) []string {
	if groupResolver == nil && wsResolver == nil {
		return []string{basePath}
	}
	wsID := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	if wsID == "" {
		return nil
	}
	if groupResolver != nil {
		if roots, err := groupResolver.RootsForWorkspace(r.Context(), wsID); err == nil && len(roots) > 0 {
			return roots
		}
	}
	if wsResolver != nil {
		if root, ok := wsResolver.RootForWorkspace(r.Context(), wsID); ok && root != "" {
			return []string{root}
		}
	}
	return nil
}
