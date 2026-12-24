package vaulthttp

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	vaultapp "github.com/samuraisatoshi/ukar/internal/app/vault"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

// VaultNavSvc is the minimal surface needed by VaultNavigationHandlers.
type VaultNavSvc interface {
	ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error)
	ListSections(cmd vault.ListSectionsCmd) ([]vault.VaultSection, error)
	ReadSection(cmd vault.ReadSectionCmd) (*vault.VaultSection, error)
}

// VaultNavigationHandlers dispatches vault.inspect and vault.manage.
//
// wsResolver, when set, scopes every request to the calling workspace's own
// vault via X-Ukar-Workspace, mirroring VaultHandlers (CD-VAULT-WORKSPACE-
// SCOPE-HARDENING) — before this fix, these two endpoints had NO workspace
// scoping at all and always returned the boot-bound UKAR vault regardless of
// caller. No header/resolver → boot-bound default (legacy, single-workspace
// behavior); header present but unresolvable → hard error, never the
// boot-bound vault.
type VaultNavigationHandlers struct {
	svc        VaultNavSvc
	wsResolver VaultRootResolver
}

// NewVaultNavigationHandlers constructs handlers backed by svc.
func NewVaultNavigationHandlers(svc VaultNavSvc) *VaultNavigationHandlers {
	return &VaultNavigationHandlers{svc: svc}
}

// WithWorkspaceRoots wires per-workspace vault scoping. Returns the handler
// for chaining. nil (the zero value) leaves every request against the
// boot-bound vault, unchanged.
func (h *VaultNavigationHandlers) WithWorkspaceRoots(r VaultRootResolver) *VaultNavigationHandlers {
	h.wsResolver = r
	return h
}

// svcFor resolves the VaultNavSvc scoped to the request's workspace — same
// resolution rules as VaultHandlers.svcFor (vault.go): falls back to the
// boot-bound default ONLY when there's no X-Ukar-Workspace header or no
// resolver wired; a header that IS present must resolve, or this errors.
func (h *VaultNavigationHandlers) svcFor(r *http.Request) (VaultNavSvc, error) {
	wsID := r.Header.Get("X-Ukar-Workspace")
	if h.wsResolver == nil || wsID == "" {
		return h.svc, nil
	}
	root, vaultRel, ok := h.wsResolver.VaultRootForWorkspace(r.Context(), wsID)
	if !ok || root == "" {
		return nil, fmt.Errorf("workspace %q not found or has no directory registered — cannot resolve its vault", wsID)
	}
	if vaultRel == "" {
		vaultRel = "obsidian-vault"
	}
	repo, err := vaultinfra.NewFilesystemVaultRepository(filepath.Join(root, vaultRel))
	if err != nil {
		return nil, fmt.Errorf("workspace %q: failed to open vault at %q: %w", wsID, vaultRel, err)
	}
	return vaultapp.NewVaultService(repo), nil
}

// Register attaches both navigation endpoints to mux.
func (h *VaultNavigationHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/vault.inspect", h.handleInspect)
	mux.HandleFunc("POST /tools/vault.manage", h.handleManage)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type vaultManageReq struct {
	Path        string `json:"path"`
	Block       string `json:"block"`
	Action      string `json:"action"`
	OllamaModel string `json:"ollama_model"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *VaultNavigationHandlers) handleInspect(w http.ResponseWriter, r *http.Request) {
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	docs, err := svc.ListDocuments(vault.ListDocumentsCmd{})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	counts := make(map[string]int)
	for _, d := range docs {
		folder := folderOf(d.Path)
		counts[folder]++
	}

	folders := make([]vault.FolderStat, 0, len(counts))
	for name, n := range counts {
		folders = append(folders, vault.FolderStat{Name: name, DocCount: n})
	}

	httputil.WriteJSON(w, http.StatusOK, vault.VaultInspectResult{
		Folders:   folders,
		TotalDocs: len(docs),
	})
}

func (h *VaultNavigationHandlers) handleManage(w http.ResponseWriter, r *http.Request) {
	var req vaultManageReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}

	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "list-blocks"
	}

	switch action {
	case "list-blocks":
		secs, err := svc.ListSections(vault.ListSectionsCmd{Path: req.Path})
		if err != nil {
			vaultErr(w, err)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"path": req.Path, "blocks": secs})

	case "read":
		if req.Block == "" {
			httputil.WriteError(w, http.StatusBadRequest, "block is required for action=read")
			return
		}
		sec, err := svc.ReadSection(vault.ReadSectionCmd{Path: req.Path, HeadingPath: req.Block})
		if err != nil {
			vaultErr(w, err)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, sec)

	default:
		httputil.WriteError(w, http.StatusBadRequest, "action must be list-blocks or read")
	}
}

// folderOf returns the leading folder component of a vault path, or "." for root docs.
func folderOf(path string) string {
	if i := strings.Index(path, "/"); i >= 0 {
		return path[:i]
	}
	return "."
}
