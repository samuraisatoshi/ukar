package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/fileformat"
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// FileFormatXPHandlers dispatches POST /tools/xml.* and plist.* requests.
// Reuses FILE_BASE_PATH set by FileFormatJYTHandlers; fails fast if absent.
type FileFormatXPHandlers struct {
	basePath      string
	wsResolver    WorkspaceRootResolver
	groupResolver GroupRootsResolver
	doingChecker  DoingCardChecker
	RAGSyncer     filemanager.RAGSyncer
}

// WithWorkspaceRoots wires workspace-scoped root resolution for XP handlers (ADR-018).
func (h *FileFormatXPHandlers) WithWorkspaceRoots(r WorkspaceRootResolver) *FileFormatXPHandlers {
	h.wsResolver = r
	return h
}

// WithGroupRoots wires group-aware root resolution for XP handlers (ADR-018).
func (h *FileFormatXPHandlers) WithGroupRoots(g GroupRootsResolver) *FileFormatXPHandlers {
	h.groupResolver = g
	return h
}

// WithDoingCardGate enforces a card in doing on mutating XP endpoints (ADR-018).
func (h *FileFormatXPHandlers) WithDoingCardGate(c DoingCardChecker) *FileFormatXPHandlers {
	h.doingChecker = c
	return h
}

// NewFileFormatXPHandlers fails fast when FILE_BASE_PATH is not set.
func NewFileFormatXPHandlers() *FileFormatXPHandlers {
	base := os.Getenv("FILE_BASE_PATH")
	if strings.TrimSpace(base) == "" {
		panic("FILE_BASE_PATH environment variable is required")
	}
	return &FileFormatXPHandlers{basePath: base}
}

// Register attaches all 12 fileformat-xp endpoints to mux.
// Write operations (set, delete-key) are wrapped with withRAGSync.
func (h *FileFormatXPHandlers) Register(mux *http.ServeMux) {
	if h.RAGSyncer == nil {
		h.RAGSyncer = filemanager.NoopRAGSyncer{}
	}
	s := h.RAGSyncer
	b := h.basePath
	// XML (6) — set and delete-key mutate; others are reads
	mux.HandleFunc("POST /tools/xml.get", h.handleXMLGet)
	mux.HandleFunc("POST /tools/xml.set", withRAGSync(h.handleXMLSet, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/xml.delete-key", withRAGSync(h.handleXMLDeleteKey, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/xml.list-keys", h.handleXMLListKeys)
	mux.HandleFunc("POST /tools/xml.schema", h.handleXMLSchema)
	mux.HandleFunc("POST /tools/xml.search", h.handleXMLSearch)
	// Plist (6) — set and delete-key mutate; others are reads
	mux.HandleFunc("POST /tools/plist.get", h.handlePlistGet)
	mux.HandleFunc("POST /tools/plist.set", withRAGSync(h.handlePlistSet, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/plist.delete-key", withRAGSync(h.handlePlistDeleteKey, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/plist.list-keys", h.handlePlistListKeys)
	mux.HandleFunc("POST /tools/plist.schema", h.handlePlistSchema)
	mux.HandleFunc("POST /tools/plist.search", h.handlePlistSearch)
}

// ── helpers ──────────────────────────────────────────────────────────────────

func (h *FileFormatXPHandlers) safeXP(w http.ResponseWriter, r *http.Request, raw string, mutate bool) (string, bool) {
	abs, roots, ok := resolveFormatPath(w, r, h.basePath, h.wsResolver, h.groupResolver, raw)
	if !ok {
		return "", false
	}
	if mutate && !enforceDoingCardGate(w, r, h.doingChecker, roots, abs) {
		return "", false
	}
	return abs, true
}

// ── XML handlers ──────────────────────────────────────────────────────────────

func (h *FileFormatXPHandlers) handleXMLGet(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.XMLGet(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handleXMLSet(w http.ResponseWriter, r *http.Request) {
	var req ffSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, true)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.XMLSet(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handleXMLDeleteKey(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, true)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.XMLDeleteKey(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handleXMLListKeys(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.XMLListKeys(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handleXMLSchema(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.XMLSchema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handleXMLSearch(w http.ResponseWriter, r *http.Request) {
	var req ffSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.XMLSearch(fp, req.Pattern)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── Plist handlers ────────────────────────────────────────────────────────────

func (h *FileFormatXPHandlers) handlePlistGet(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.PlistGet(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handlePlistSet(w http.ResponseWriter, r *http.Request) {
	var req ffSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, true)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.PlistSet(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handlePlistDeleteKey(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, true)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.PlistDeleteKey(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handlePlistListKeys(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.PlistListKeys(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handlePlistSchema(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.PlistSchema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatXPHandlers) handlePlistSearch(w http.ResponseWriter, r *http.Request) {
	var req ffSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeXP(w, r, req.FilePath, false)
	if !ok {
		return
	}
	result, err := fileformat.PlistSearch(fp, req.Pattern)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
