package vaulthttp

import (
	"context"
	"net/http"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// WorkspaceRootResolver resolves the root directory for a workspace by ID.
// Returns ("", false) when the workspace is unknown or has no registered directory.
type WorkspaceRootResolver interface {
	RootForWorkspace(ctx context.Context, workspaceID string) (string, bool)
}

// GroupRootsResolver resolves the set of filesystem roots a request's workspace
// may reach — its whole group (orchestrator + components), request root first
// (EP-FSGROUP-ADOPT, CD-FSGRP-A1). Satisfied by app/workspace.GroupRootsResolver.
// nil → fall back to the single-root wsResolver / FILE_BASE_PATH.
type GroupRootsResolver interface {
	RootsForWorkspace(ctx context.Context, workspaceID string) ([]string, error)
}

// FileManagerReadHandlers dispatches POST /tools/file.read, file.read-section,
// file.search, file.info requests. Paths are resolved relative to the workspace
// root (from X-Ukar-Workspace header via resolver), falling back to FILE_BASE_PATH.
type FileManagerReadHandlers struct {
	defaultBasePath string
	wsResolver      WorkspaceRootResolver // nil → always use defaultBasePath
	groupResolver   GroupRootsResolver    // nil → single-root fallback (CD-FSGRP-A1)
	domainMapLookup filemanager.DomainMapLookupFn
	symbolLookup    filemanager.SymbolLookupFn
}

// WithGroupRoots wires the group-aware roots resolver (CD-FSGRP-A1). Returns the
// handler for chaining. nil leaves the single-root behaviour unchanged.
func (h *FileManagerReadHandlers) WithGroupRoots(g GroupRootsResolver) *FileManagerReadHandlers {
	h.groupResolver = g
	return h
}

// WithDomainMapLookup wires Tier 1 symbol resolution for the source outline
// path (CD-SOURCE-READ-CONSULTIVE-OUTLINE) — a free, indexed domain-map lookup
// tried before the live LSP fallback. Returns the handler for chaining. nil
// (the default) disables Tier 1, falling straight to symbolLookup (Tier 2).
func (h *FileManagerReadHandlers) WithDomainMapLookup(fn filemanager.DomainMapLookupFn) *FileManagerReadHandlers {
	h.domainMapLookup = fn
	return h
}

// NewFileManagerReadHandlers constructs the handler. resolver may be nil (static
// FILE_BASE_PATH only). Panics when FILE_BASE_PATH is not set.
// Injects lsp.DocumentSymbols as the default symbol lookup implementation
// (CD-SOURCE-READ-CONSULTIVE-OUTLINE, Tier 2 for the source outline path).
func NewFileManagerReadHandlers(resolver WorkspaceRootResolver) *FileManagerReadHandlers {
	base := os.Getenv("FILE_BASE_PATH")
	if strings.TrimSpace(base) == "" {
		panic("FILE_BASE_PATH environment variable is required")
	}
	lookup := filemanager.SymbolLookupFn(func(filePath string) ([]filemanager.SymbolInfo, error) {
		res, err := lsp.DocumentSymbols(context.Background(), filePath)
		if err != nil {
			return nil, err
		}
		infos := make([]filemanager.SymbolInfo, len(res.Symbols))
		for i, s := range res.Symbols {
			infos[i] = filemanager.SymbolInfo{Name: s.Name, Kind: string(s.Kind), StartLine: s.Line}
		}
		return infos, nil
	})
	return &FileManagerReadHandlers{defaultBasePath: base, wsResolver: resolver, symbolLookup: lookup}
}

// Register attaches all 4 file-manager read endpoints to mux.
func (h *FileManagerReadHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/file.read", h.handleRead)
	mux.HandleFunc("POST /tools/file.read-section", h.handleReadSection)
	mux.HandleFunc("POST /tools/file.search", h.handleSearch)
	mux.HandleFunc("POST /tools/file.info", h.handleInfo)
}

// rootsFor resolves the effective filesystem roots for a request. It prefers the
// group roots (X-Ukar-Workspace → GroupRootsResolver, CD-FSGRP-A1), falls back to
// the single workspace root (legacy wsResolver), then to FILE_BASE_PATH.
func (h *FileManagerReadHandlers) rootsFor(r *http.Request) []string {
	wsID := r.Header.Get("X-Ukar-Workspace")
	if h.groupResolver != nil && wsID != "" {
		if roots, err := h.groupResolver.RootsForWorkspace(r.Context(), wsID); err == nil && len(roots) > 0 {
			return roots
		}
	}
	if h.wsResolver != nil && wsID != "" {
		if root, ok := h.wsResolver.RootForWorkspace(r.Context(), wsID); ok && root != "" {
			return []string{root}
		}
	}
	return []string{h.defaultBasePath}
}

// safeFMFor resolves path within the request's group roots via the unified
// pathsafe.ConfineToGroup (CD-FSGRP-C2): relative paths anchor to the primary
// (request) root; absolute paths are accepted inside any group root; anything
// escaping every root is rejected.
func (h *FileManagerReadHandlers) safeFMFor(r *http.Request, p string) (string, bool) {
	abs, err := fsconfine.Resolve(h.rootsFor(r), p)
	if err != nil {
		return "", false
	}
	return abs, true
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type fmReadReq struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
	wire.Opts
}

type fmSectionReq struct {
	Path    string `json:"path"`
	Heading string `json:"heading"`
	wire.Opts
}

type fmSearchReq struct {
	Path         string `json:"path"`
	Pattern      string `json:"pattern"`
	ContextLines int    `json:"context_lines"`
	wire.Opts
}

type fmInfoReq struct {
	Path string `json:"path"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

// writeReadErr maps a read error to the legacy status: blocked 403, else 404.
func writeReadErr(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "blocked") {
		httputil.WriteError(w, http.StatusForbidden, err.Error())
	} else {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
	}
}

func (h *FileManagerReadHandlers) handleRead(w http.ResponseWriter, r *http.Request) {
	var req fmReadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	abs, ok := h.safeFMFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if req.IfHash != "" || f != wire.FormatFull {
		lines, hash, err := filemanager.ReadLines(abs)
		if err != nil {
			writeReadErr(w, err)
			return
		}
		if req.IfHash == hash {
			wire.Write(w, http.StatusOK, wire.Unchanged{Unchanged: true, Hash: hash}, nil)
			return
		}
		if f != wire.FormatFull {
			if h.writeOutline(w, r, abs, req) {
				return
			}
			if shunt, err := filemanager.CheckLargeUnboundedRead(abs, req.Offset, req.Limit, filemanager.ShuntConfigFromEnv()); err == nil && shunt.Blocked {
				httputil.WriteError(w, http.StatusUnprocessableEntity, shunt.Message)
				return
			}
			path := displayPath(h.rootsFor(r), abs, req.Path)
			wire.Write(w, http.StatusOK, buildFileBrief(path, hash, lines, req.Opts, req.Offset, req.Limit), req.Fields)
			return
		}
	}
	if h.writeOutline(w, r, abs, req) {
		return
	}
	if shunt, err := filemanager.CheckLargeUnboundedRead(abs, req.Offset, req.Limit, filemanager.ShuntConfigFromEnv()); err == nil && shunt.Blocked {
		httputil.WriteError(w, http.StatusUnprocessableEntity, shunt.Message)
		return
	}
	result, err := filemanager.ReadFile(abs, req.Offset, req.Limit)
	if err != nil {
		writeReadErr(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// writeOutline answers a read with no range on a source file with the consultive outline
// (CD-SOURCE-READ-CONSULTIVE-OUTLINE), in the full and in the brief format; it reports whether it did.
func (h *FileManagerReadHandlers) writeOutline(w http.ResponseWriter, r *http.Request, abs string, req fmReadReq) bool {
	if req.Offset >= 1 || req.Limit >= 1 {
		return false
	}
	outline, ok, err := filemanager.TryReadSourceOutline(abs, r.Header.Get("X-Ukar-Workspace"), h.domainMapLookup, h.symbolLookup)
	if err != nil || !ok {
		return false
	}
	httputil.WriteJSON(w, http.StatusOK, outline)
	return true
}

func (h *FileManagerReadHandlers) handleReadSection(w http.ResponseWriter, r *http.Request) {
	var req fmSectionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" || req.Heading == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path and heading are required")
		return
	}
	abs, ok := h.safeFMFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if req.IfHash != "" || f != wire.FormatFull {
		res, hash, err := filemanager.ReadSectionHashed(abs, req.Heading)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.IfHash == hash {
			wire.Write(w, http.StatusOK, wire.Unchanged{Unchanged: true, Hash: hash}, nil)
			return
		}
		if f != wire.FormatFull {
			path := displayPath(h.rootsFor(r), abs, req.Path)
			wire.Write(w, http.StatusOK, buildSectionBrief(path, hash, res, req.Opts), req.Fields)
			return
		}
	}
	result, err := filemanager.ReadSection(abs, req.Heading)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileManagerReadHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req fmSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" || req.Pattern == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path and pattern are required")
		return
	}
	abs, ok := h.safeFMFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	offset, cursorHash, err := req.PageCursor()
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, hash, err := filemanager.SearchInFileHashed(abs, req.Pattern, req.ContextLines)
	if err != nil {
		writeReadErr(w, err)
		return
	}
	if f != wire.FormatFull {
		if !wire.CursorMatches(cursorHash, hash) {
			httputil.WriteError(w, http.StatusConflict, wire.ErrCursorStale)
			return
		}
		ctx := req.ContextLines
		if ctx < 0 {
			ctx = 3
		}
		path := displayPath(h.rootsFor(r), abs, req.Path)
		wire.Write(w, http.StatusOK, buildSearchBrief(path, hash, result, ctx, offset, req.Opts), req.Fields)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileManagerReadHandlers) handleInfo(w http.ResponseWriter, r *http.Request) {
	var req fmInfoReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	abs, ok := h.safeFMFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	result, err := filemanager.GetFileInfo(abs)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
