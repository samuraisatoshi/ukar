package vaulthttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	vaultapp "github.com/samuraisatoshi/ukar/internal/app/vault"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

// VaultSvc is the domain surface consumed by HTTP handlers.
type VaultSvc interface {
	ReadSection(cmd vault.ReadSectionCmd) (*vault.VaultSection, error)
	WriteSection(cmd vault.WriteSectionCmd) (*vault.VaultSection, error)
	ReadRaw(cmd vault.ReadRawCmd) (string, error)
	ReadFrontmatter(cmd vault.ReadFrontmatterCmd) (*vault.VaultFrontmatter, error)
	WriteFrontmatter(cmd vault.WriteFrontmatterCmd) (*vault.VaultFrontmatter, error)
	CreateDocument(cmd vault.CreateDocumentCmd) (*vault.VaultDocument, error)
	ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error)
	Search(cmd vault.SearchCmd) ([]vault.SearchResult, error)
	ReadTable(cmd vault.ReadTableCmd) (*vault.VaultTable, error)
	AddTableRow(cmd vault.AddTableRowCmd) (*vault.VaultTable, error)
	UpdateTableRow(cmd vault.UpdateTableRowCmd) (*vault.VaultTable, error)
}

// VaultDeps bundles dependencies for VaultHandlers.
type VaultDeps struct {
	Svc VaultSvc
}

// VaultRootResolver resolves a workspace's vault location (Directory +
// VaultRel), independently of git/worktree resolution (CD-WORKSPACE-VAULTREL-
// FIELD, CD-VAULT-WORKSPACE-SCOPE-HARDENING).
type VaultRootResolver interface {
	VaultRootForWorkspace(ctx context.Context, workspaceID string) (root, vaultRel string, ok bool)
}

// VaultHandlers dispatches /vault/* requests.
//
// wsResolver, when set, scopes every request to the calling workspace's own
// vault (<workspace.Directory>/<workspace.VaultRel, default "obsidian-vault">)
// via X-Ukar-Workspace. A missing header (or nil resolver) keeps the boot-bound
// single vault (d.Svc) — the legacy single-workspace behavior. But a header
// that IS present and fails to resolve (unknown workspace, no Directory, or
// the per-request repository fails to construct) is now a hard error, never a
// silent fallback to the boot-bound vault — CD-VAULT-WORKSPACE-SCOPE-HARDENING,
// closing the gap CD-VAULT-CREATE-DOC-WORKSPACE-SCOPE left open: a caller
// whose workspace didn't resolve was silently reading/writing the UKAR's own
// vault instead of getting an error.
type VaultHandlers struct {
	d          VaultDeps
	wsResolver VaultRootResolver
}

// WithWorkspaceRoots wires per-workspace vault scoping. Returns the handler for
// chaining. nil (the zero value) leaves every request against the boot-bound
// vault, unchanged.
func (h *VaultHandlers) WithWorkspaceRoots(r VaultRootResolver) *VaultHandlers {
	h.wsResolver = r
	return h
}

// svcFor resolves the VaultSvc scoped to the request's workspace. Falls back
// to the boot-bound default (h.d.Svc) ONLY when there's no X-Ukar-Workspace
// header or no resolver wired (no hint given at all — legacy single-workspace
// behavior). A header that IS present must resolve to a real workspace vault;
// any failure returns an error instead of silently using the boot-bound vault.
func (h *VaultHandlers) svcFor(r *http.Request) (VaultSvc, error) {
	wsID := r.Header.Get("X-Ukar-Workspace")
	if h.wsResolver == nil || wsID == "" {
		return h.d.Svc, nil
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

// vaultErr maps domain errors to HTTP status codes.
// ErrInvalidInput → 400; ErrNotFound → 404; everything else → 500.
func vaultErr(w http.ResponseWriter, err error) {
	var inv *vault.ErrInvalidInput
	if errors.As(err, &inv) {
		httputil.WriteError(w, http.StatusBadRequest, inv.Msg)
		return
	}
	if errors.Is(err, vault.ErrNotFound) {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httputil.WriteError(w, http.StatusInternalServerError, err.Error())
}

// NewVaultHandlers constructs VaultHandlers.
func NewVaultHandlers(d VaultDeps) *VaultHandlers { return &VaultHandlers{d: d} }

// Register attaches every vault endpoint to mux under /tools/vault.*.
func (h *VaultHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/vault.read-section", h.handleReadSection)
	mux.HandleFunc("POST /tools/vault.write-section", h.handleWriteSection)
	mux.HandleFunc("POST /tools/vault.read-raw", h.handleReadRaw)
	mux.HandleFunc("POST /tools/vault.read-frontmatter", h.handleReadFrontmatter)
	mux.HandleFunc("POST /tools/vault.write-frontmatter", h.handleWriteFrontmatter)
	mux.HandleFunc("POST /tools/vault.create-document", h.handleCreateDocument)
	mux.HandleFunc("POST /tools/vault.list-documents", h.handleListDocuments)
	mux.HandleFunc("POST /tools/vault.search", h.handleSearch)
	mux.HandleFunc("POST /tools/vault.read-table", h.handleReadTable)
	mux.HandleFunc("POST /tools/vault.add-table-row", h.handleAddTableRow)
	mux.HandleFunc("POST /tools/vault.update-table-row", h.handleUpdateTableRow)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type vaultReadSectionReq struct {
	Path        string `json:"path"`
	HeadingPath string `json:"headingPath"`
}

type vaultWriteSectionReq struct {
	Path    string `json:"path"`
	Heading string `json:"heading"`
	Content string `json:"content"`
	Mode    string `json:"mode"`
}

type vaultReadFrontmatterReq struct {
	Path string `json:"path"`
}

type vaultReadRawReq struct {
	Path string `json:"path"`
}

type vaultReadRawResp struct {
	Content string `json:"content"`
}

type vaultWriteFrontmatterReq struct {
	Path    string         `json:"path"`
	Updates map[string]any `json:"updates"`
}

type vaultCreateDocumentReq struct {
	Path         string            `json:"path"`
	Frontmatter  map[string]any    `json:"frontmatter"`
	Body         string            `json:"body"`
	Template     string            `json:"template"`
	TemplateVars map[string]string `json:"templateVars"`
}

type vaultListDocumentsReq struct {
	Folder string `json:"folder"`
}

type vaultSearchReq struct {
	Query  string `json:"query"`
	Folder string `json:"folder"`
}

type vaultReadTableReq struct {
	Path       string `json:"path"`
	Heading    string `json:"heading"`
	TableIndex int    `json:"tableIndex"`
}

type vaultAddTableRowReq struct {
	Path       string   `json:"path"`
	Values     []string `json:"values"`
	Heading    string   `json:"heading"`
	TableIndex int      `json:"tableIndex"`
}

type vaultUpdateTableRowReq struct {
	Path        string            `json:"path"`
	MatchColumn string            `json:"matchColumn"`
	MatchValue  string            `json:"matchValue"`
	Updates     map[string]string `json:"updates"`
	Heading     string            `json:"heading"`
	TableIndex  int               `json:"tableIndex"`
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *VaultHandlers) handleReadSection(w http.ResponseWriter, r *http.Request) {
	var req vaultReadSectionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.HeadingPath == "" {
		httputil.WriteError(w, http.StatusBadRequest, "headingPath is required")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.ReadSection(vault.ReadSectionCmd{Path: req.Path, HeadingPath: req.HeadingPath})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleWriteSection(w http.ResponseWriter, r *http.Request) {
	var req vaultWriteSectionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.Heading == "" {
		httputil.WriteError(w, http.StatusBadRequest, "heading is required")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.WriteSection(vault.WriteSectionCmd{
		Path:    req.Path,
		Heading: req.Heading,
		Content: req.Content,
		Mode:    req.Mode,
	})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// handleReadRaw exposes VaultService.ReadRaw over HTTP (CD-WEB-024) — the
// document's exact on-disk text (frontmatter + body, verbatim), previously
// only reachable internally (vault_compress/vault_dedup). Unlike
// handleReadSection, this needs no headingPath: the SPA's scope-doc viewer
// wants the whole file, not one heading, and ReadSection has no "whole
// document" mode.
func (h *VaultHandlers) handleReadRaw(w http.ResponseWriter, r *http.Request) {
	var req vaultReadRawReq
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
	content, err := svc.ReadRaw(vault.ReadRawCmd{Path: req.Path})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, vaultReadRawResp{Content: content})
}

func (h *VaultHandlers) handleReadFrontmatter(w http.ResponseWriter, r *http.Request) {
	var req vaultReadFrontmatterReq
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
	result, err := svc.ReadFrontmatter(vault.ReadFrontmatterCmd{Path: req.Path})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleWriteFrontmatter(w http.ResponseWriter, r *http.Request) {
	var req vaultWriteFrontmatterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if len(req.Updates) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "updates must not be empty")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.WriteFrontmatter(vault.WriteFrontmatterCmd{Path: req.Path, Updates: req.Updates})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleCreateDocument(w http.ResponseWriter, r *http.Request) {
	var req vaultCreateDocumentReq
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
	result, err := svc.CreateDocument(vault.CreateDocumentCmd{
		Path:         req.Path,
		Frontmatter:  req.Frontmatter,
		Body:         req.Body,
		Template:     req.Template,
		TemplateVars: req.TemplateVars,
	})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, result)
}

func (h *VaultHandlers) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	var req vaultListDocumentsReq
	if r.ContentLength > 0 {
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.ListDocuments(vault.ListDocumentsCmd{Folder: req.Folder})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req vaultSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.Search(vault.SearchCmd{Query: req.Query, Folder: req.Folder})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleReadTable(w http.ResponseWriter, r *http.Request) {
	var req vaultReadTableReq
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
	result, err := svc.ReadTable(vault.ReadTableCmd{
		Path:       req.Path,
		Heading:    req.Heading,
		TableIndex: req.TableIndex,
	})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleAddTableRow(w http.ResponseWriter, r *http.Request) {
	var req vaultAddTableRowReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if len(req.Values) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "values must not be empty")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.AddTableRow(vault.AddTableRowCmd{
		Path:       req.Path,
		Values:     req.Values,
		Heading:    req.Heading,
		TableIndex: req.TableIndex,
	})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *VaultHandlers) handleUpdateTableRow(w http.ResponseWriter, r *http.Request) {
	var req vaultUpdateTableRowReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.MatchColumn == "" {
		httputil.WriteError(w, http.StatusBadRequest, "matchColumn is required")
		return
	}
	if len(req.Updates) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "updates must not be empty")
		return
	}
	svc, err := h.svcFor(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	result, err := svc.UpdateTableRow(vault.UpdateTableRowCmd{
		Path:        req.Path,
		MatchColumn: req.MatchColumn,
		MatchValue:  req.MatchValue,
		Updates:     req.Updates,
		Heading:     req.Heading,
		TableIndex:  req.TableIndex,
	})
	if err != nil {
		vaultErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
