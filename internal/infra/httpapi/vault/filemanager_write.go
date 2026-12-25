package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
)

// FileManagerWriteHandlers dispatches POST /tools/file.edit-lines, file.edit-symbol,
// file.append-section, file.add-heading, file.write-section, file.add-bullet,
// file.delete, file.move.
// FILE_BASE_PATH is required at startup.
type FileManagerWriteHandlers struct {
	basePath      string
	wsResolver    WorkspaceRootResolver // nil → always use basePath (CD-960)
	groupResolver GroupRootsResolver    // nil → single-root fallback (CD-FSGRP-A1)
	symbolLookup  filemanager.SymbolLookupFn
	// domainMapLookup is Tier 1 for file.edit-symbol/file.read-symbol
	// (CD-FILE-EDIT-SYMBOL-REWRITE) — nil disables Tier 1, falling straight to
	// symbolLookup (Tier 2, LSP, unchanged single-line behaviour).
	domainMapLookup filemanager.DomainMapLookupFn
	RAGSyncer       filemanager.RAGSyncer
	doingChecker    DoingCardChecker
	// fingerprint reads hash and lines after a write; nil uses filemanager.Fingerprint (test seam).
	fingerprint func(absPath string) (string, int, error)
}

// WithDoingCardGate enables server-side doing-card enforcement for code writes (ADR-018).
func (h *FileManagerWriteHandlers) WithDoingCardGate(c DoingCardChecker) *FileManagerWriteHandlers {
	h.doingChecker = c
	return h
}

// WithGroupRoots wires the group-aware roots resolver (CD-FSGRP-A1). Returns the
// handler for chaining. nil leaves the single-root behaviour unchanged.
func (h *FileManagerWriteHandlers) WithGroupRoots(g GroupRootsResolver) *FileManagerWriteHandlers {
	h.groupResolver = g
	return h
}

// WithDomainMapLookup wires Tier 1 symbol resolution (CD-FILE-EDIT-SYMBOL-
// REWRITE) — a free, indexed domain-map lookup tried before the live LSP
// fallback. Returns the handler for chaining. nil (the default) disables
// Tier 1, so file.edit-symbol keeps today's LSP-only, single-line behaviour.
func (h *FileManagerWriteHandlers) WithDomainMapLookup(fn filemanager.DomainMapLookupFn) *FileManagerWriteHandlers {
	h.domainMapLookup = fn
	return h
}

// NewFileManagerWriteHandlers fails fast when FILE_BASE_PATH is not set.
func NewFileManagerWriteHandlers(resolver WorkspaceRootResolver) *FileManagerWriteHandlers {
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
	return &FileManagerWriteHandlers{basePath: base, wsResolver: resolver, symbolLookup: lookup}
}

// Register attaches all 9 file-manager write endpoints to mux.
// Each mutating route is wrapped with withRAGSync so the RAG index stays current.
func (h *FileManagerWriteHandlers) Register(mux *http.ServeMux) {
	if h.RAGSyncer == nil {
		h.RAGSyncer = filemanager.NoopRAGSyncer{}
	}
	s := h.RAGSyncer
	b := h.basePath
	mux.HandleFunc("POST /tools/file.create", withRAGSync(h.handleCreate, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.edit-lines", withRAGSync(h.handleEditLines, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.edit-symbol", withRAGSync(h.handleEditSymbol, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.append-section", withRAGSync(h.handleAppendSection, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.add-heading", withRAGSync(h.handleAddHeading, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.write-section", withRAGSync(h.handleWriteSection, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.add-bullet", withRAGSync(h.handleAddBullet, s, syncIndex(b)))
	mux.HandleFunc("POST /tools/file.delete", withRAGSync(h.handleDelete, s, syncDelete(b)))
	mux.HandleFunc("POST /tools/file.move", withRAGSync(h.handleMove, s, syncMove(b)))
}

// rootsForW resolves the effective filesystem roots for a write request: group roots first
// (X-Ukar-Workspace → GroupRootsResolver, CD-FSGRP-A1), then the single workspace root.
// When workspace resolvers are wired, an empty or unknown workspace header yields nil roots
// so the write fails closed instead of landing in FILE_BASE_PATH (CD-WSISO-02).
func (h *FileManagerWriteHandlers) rootsForW(r *http.Request) []string {
	wsID := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	if h.groupResolver == nil && h.wsResolver == nil {
		return []string{h.basePath}
	}
	if wsID == "" {
		return nil
	}
	if h.groupResolver != nil {
		if roots, err := h.groupResolver.RootsForWorkspace(r.Context(), wsID); err == nil && len(roots) > 0 {
			return roots
		}
	}
	if h.wsResolver != nil {
		if root, ok := h.wsResolver.RootForWorkspace(r.Context(), wsID); ok && root != "" {
			return []string{root}
		}
	}
	return nil
}

// safeFMWFor resolves path within the request's group roots via the unified
// pathsafe.ConfineToGroup (CD-FSGRP-C2): relative anchors to the primary root,
// absolute accepted inside any group root, escapes rejected.
func (h *FileManagerWriteHandlers) safeFMWFor(r *http.Request, p string) (string, bool) {
	abs, err := fsconfine.Resolve(h.rootsForW(r), p)
	if err != nil {
		return "", false
	}
	return abs, true
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type fmCreateReq struct {
	Path      string         `json:"path"`
	Type      string         `json:"type,omitempty"`
	Overwrite bool           `json:"overwrite"`
	Sections  map[string]any `json:"sections"`
	wire.Opts
}

type fmEditLinesReq struct {
	Path              string `json:"path"`
	StartLine         int    `json:"start_line"`
	EndLine           int    `json:"end_line"`
	NewContent        string `json:"new_content"`
	ExpectedFirstLine string `json:"expected_first_line"`
	ExpectedLastLine  string `json:"expected_last_line"`
	wire.Opts
}

type fmEditSymbolReq struct {
	Path       string `json:"path"`
	Symbol     string `json:"symbol"`
	Kind       string `json:"kind"`
	Container  string `json:"container"`
	NewContent string `json:"new_content"`
	wire.Opts
}

type fmSectionWriteReq struct {
	Path    string `json:"path"`
	Heading string `json:"heading"`
	Content string `json:"content"`
	wire.Opts
}

type fmAddHeadingReq struct {
	Path    string `json:"path"`
	Heading string `json:"heading"`
	Level   int    `json:"level"`
	Content string `json:"content"`
	wire.Opts
}

type fmAddBulletReq struct {
	Path    string `json:"path"`
	Bullet  string `json:"bullet"`
	Section string `json:"section"`
	wire.Opts
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *FileManagerWriteHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req fmCreateReq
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
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusForbidden, "path traversal or unsafe path rejected")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	result, err := filemanager.CreateFile(abs, req.Type, req.Sections, req.Overwrite)

	if err != nil {
		switch {
		case errors.Is(err, filemanager.ErrFileExists):
			httputil.WriteError(w, http.StatusConflict, err.Error())
		case strings.Contains(err.Error(), "blocked"):
			httputil.WriteError(w, http.StatusForbidden, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	h.respondMutation(w, r, http.StatusCreated, f, req.Opts, abs, req.Path, pre, result)
}

func (h *FileManagerWriteHandlers) handleEditLines(w http.ResponseWriter, r *http.Request) {
	var req fmEditLinesReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" || req.StartLine == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "path and start_line are required")
		return
	}
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	result, err := filemanager.EditLines(abs, req.StartLine, req.EndLine, req.NewContent, req.ExpectedFirstLine, req.ExpectedLastLine)
	if err != nil {
		if strings.Contains(err.Error(), "blocked") {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
		} else {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	h.respondMutation(w, r, http.StatusOK, f, req.Opts, abs, req.Path, pre, result)
}

func (h *FileManagerWriteHandlers) handleEditSymbol(w http.ResponseWriter, r *http.Request) {
	var req fmEditSymbolReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" || req.Symbol == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path and symbol are required")
		return
	}
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	wsID := r.Header.Get("X-Ukar-Workspace")
	resolver := filemanager.NewSymbolResolver(h.domainMapLookup, h.symbolLookup)
	result, err := filemanager.EditSymbol(abs, wsID, req.Symbol, req.Kind, req.Container, req.NewContent, resolver)
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "blocked"):
			httputil.WriteError(w, http.StatusForbidden, err.Error())
		case strings.Contains(err.Error(), "not found"):
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case strings.Contains(err.Error(), "ambiguous"):
			httputil.WriteError(w, http.StatusConflict, err.Error())
		default:
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	h.respondMutation(w, r, http.StatusOK, f, req.Opts, abs, req.Path, pre, result)
}

func (h *FileManagerWriteHandlers) handleAppendSection(w http.ResponseWriter, r *http.Request) {
	h.sectionWrite(w, r, filemanager.AppendSection)
}

func (h *FileManagerWriteHandlers) handleWriteSection(w http.ResponseWriter, r *http.Request) {
	h.sectionWrite(w, r, filemanager.WriteSection)
}

// sectionWrite serves append-section and write-section (same request and errors).
func (h *FileManagerWriteHandlers) sectionWrite(w http.ResponseWriter, r *http.Request,
	op func(absPath, heading, content string) (filemanager.FileWriteSectionResult, error)) {
	var req fmSectionWriteReq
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
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	result, err := op(abs, req.Heading, req.Content)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.respondMutation(w, r, http.StatusOK, f, req.Opts, abs, req.Path, pre, result)
}

func (h *FileManagerWriteHandlers) handleAddHeading(w http.ResponseWriter, r *http.Request) {
	var req fmAddHeadingReq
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
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	if err := filemanager.AddHeading(abs, req.Heading, req.Level, req.Content); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.respondMutation(w, r, http.StatusOK, f, req.Opts, abs, req.Path, pre, map[string]string{"path": req.Path})
}

func (h *FileManagerWriteHandlers) handleAddBullet(w http.ResponseWriter, r *http.Request) {
	var req fmAddBulletReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.Path == "" || req.Bullet == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path and bullet are required")
		return
	}
	abs, ok := h.safeFMWFor(r, req.Path)
	if !ok {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	if !h.checkDoingCardGate(w, r, abs) {
		return
	}
	pre := h.preLines(f, abs)
	if err := filemanager.AddBullet(abs, req.Bullet, req.Section); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.respondMutation(w, r, http.StatusOK, f, req.Opts, abs, req.Path, pre, map[string]string{"path": req.Path})
}

// ── Delete / Move DTOs ────────────────────────────────────────────────────────

type fmDeleteReq struct {
	Path string `json:"path"`
	wire.Opts
}

type fmMoveReq struct {
	From string `json:"from"`
	To   string `json:"to"`
	wire.Opts
}

// ── Delete / Move handlers ────────────────────────────────────────────────────

func (h *FileManagerWriteHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req fmDeleteReq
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
	// Removal goes through os.Root (CD-FSGRP-CONFINE-SYMLINK-ESCAPE): a link that leaves the root is refused.
	c, err := fsconfine.Open(h.rootsForW(r), req.Path)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	defer c.Close()
	if !h.checkDoingCardGate(w, r, filepath.Join(c.Root.Name(), c.Rel)) {
		return
	}
	if err := c.Root.Remove(c.Rel); err != nil {
		if os.IsNotExist(err) {
			httputil.WriteError(w, http.StatusNotFound, "file not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, deleteReceipt{OK: true, Deleted: true}, req.Fields)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"path": req.Path, "deleted": "true"})
}

func (h *FileManagerWriteHandlers) handleMove(w http.ResponseWriter, r *http.Request) {
	var req fmMoveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.From == "" || req.To == "" {
		httputil.WriteError(w, http.StatusBadRequest, "from and to are required")
		return
	}
	// Both ends are resolved through os.Root (CD-FSGRP-CONFINE-SYMLINK-ESCAPE): a link that leaves the root is refused.
	c, relTo, err := fsconfine.OpenMove(h.rootsForW(r), req.From, req.To)
	if err != nil {
		if errors.Is(err, fsconfine.ErrCrossRoot) {
			httputil.WriteError(w, http.StatusBadRequest, "from and to must be in the same workspace root")
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe path")
		return
	}
	defer c.Close()
	if !h.checkDoingCardGate(w, r, filepath.Join(c.Root.Name(), c.Rel), filepath.Join(c.Root.Name(), relTo)) {
		return
	}
	if dir := filepath.Dir(relTo); dir != "." {
		if err := c.Root.MkdirAll(dir, 0o755); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid or unsafe to path")
			return
		}
	}
	if err := c.Root.Rename(c.Rel, relTo); err != nil {
		if os.IsNotExist(err) {
			httputil.WriteError(w, http.StatusNotFound, "source file not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f != wire.FormatFull {
		h.moveReceipt(w, r, req)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"from": req.From, "to": req.To})
}

// moveReceipt answers a done move with the hash of the file at its new place.
// A failed read-back after the move never turns the done move into an error.
func (h *FileManagerWriteHandlers) moveReceipt(w http.ResponseWriter, r *http.Request, req fmMoveReq) {
	rc := moveReceipt{OK: true}
	abs, ok := h.safeFMWFor(r, req.To)
	var err error
	if ok {
		var hash string
		if hash, _, err = h.fp()(abs); err == nil {
			rc.Hash = &hash
		}
	}
	if rc.Hash == nil {
		slog.Warn("file move applied; receipt read-back failed", "to", req.To, "resolved", ok, "err", err)
		rc.ReceiptPartial = true
	}
	wire.Write(w, http.StatusOK, rc, req.Fields)
}

func resolveFormatPath(w http.ResponseWriter, r *http.Request, basePath string, wsResolver WorkspaceRootResolver, groupResolver GroupRootsResolver, raw string) (string, []string, bool) {
	if strings.TrimSpace(raw) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return "", nil, false
	}
	roots := resolveFormatRoots(r, basePath, wsResolver, groupResolver)
	if groupResolver != nil || wsResolver != nil {
		abs, err := fsconfine.Resolve(roots, raw)
		if err != nil {
			httputil.WriteError(w, http.StatusForbidden, "path traversal or unsafe path rejected")
			return "", roots, false
		}
		return abs, roots, true
	}
	full, cleanBase := filepath.Join(basePath, raw), filepath.Clean(basePath)
	if strings.Contains(raw, "..") || (!strings.HasPrefix(full, cleanBase+string(filepath.Separator)) && full != cleanBase) {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return "", roots, false
	}
	return full, roots, true
}
