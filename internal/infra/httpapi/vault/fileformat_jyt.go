package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/fileformat"
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// FileFormatJYTHandlers dispatches POST /tools/json.*, yaml.*, toml.* requests.
// All file operations are bounded to basePath; FILE_BASE_PATH is required at startup.
type FileFormatJYTHandlers struct {
	basePath  string
	RAGSyncer filemanager.RAGSyncer
}

// NewFileFormatJYTHandlers fails fast when FILE_BASE_PATH is not set.
func NewFileFormatJYTHandlers() *FileFormatJYTHandlers {
	base := os.Getenv("FILE_BASE_PATH")
	if strings.TrimSpace(base) == "" {
		panic("FILE_BASE_PATH environment variable is required")
	}
	return &FileFormatJYTHandlers{basePath: base}
}

// Register attaches all 15 fileformat-jyt endpoints to mux.
// Write operations (array-push, delete-key, add-comment, set) are wrapped with withRAGSync.
func (h *FileFormatJYTHandlers) Register(mux *http.ServeMux) {
	if h.RAGSyncer == nil {
		h.RAGSyncer = filemanager.NoopRAGSyncer{}
	}
	s := h.RAGSyncer
	b := h.basePath
	// JSON (4) — array-push and delete-key mutate; list-keys and schema are reads
	mux.HandleFunc("POST /tools/json.array-push", withRAGSync(h.handleJSONArrayPush, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/json.delete-key", withRAGSync(h.handleJSONDeleteKey, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/json.list-keys", h.handleJSONListKeys)
	mux.HandleFunc("POST /tools/json.schema", h.handleJSONSchema)
	// YAML (5) — add-comment and delete-key mutate; others are reads
	mux.HandleFunc("POST /tools/yaml.add-comment", withRAGSync(h.handleYAMLAddComment, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/yaml.delete-key", withRAGSync(h.handleYAMLDeleteKey, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/yaml.list-keys", h.handleYAMLListKeys)
	mux.HandleFunc("POST /tools/yaml.schema", h.handleYAMLSchema)
	mux.HandleFunc("POST /tools/yaml.search", h.handleYAMLSearch)
	// TOML (6) — set and delete-key mutate; others are reads
	mux.HandleFunc("POST /tools/toml.get", h.handleTOMLGet)
	mux.HandleFunc("POST /tools/toml.set", withRAGSync(h.handleTOMLSet, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/toml.delete-key", withRAGSync(h.handleTOMLDeleteKey, s, syncFilePath(b)))
	mux.HandleFunc("POST /tools/toml.list-keys", h.handleTOMLListKeys)
	mux.HandleFunc("POST /tools/toml.schema", h.handleTOMLSchema)
	mux.HandleFunc("POST /tools/toml.search", h.handleTOMLSearch)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ffFileReq struct {
	FilePath string `json:"file_path"`
}

type ffKeyReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
}

type ffSearchReq struct {
	FilePath string `json:"file_path"`
	Pattern  string `json:"pattern"`
}

type ffArrayPushReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

type ffSetReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

type ffCommentReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Comment  string `json:"comment"`
}

// ── helpers ──────────────────────────────────────────────────────────────────

// safeFF resolves the requested path relative to basePath and rejects traversal.
func (h *FileFormatJYTHandlers) safeFF(w http.ResponseWriter, raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return "", false
	}
	if strings.Contains(raw, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return "", false
	}
	full := filepath.Join(h.basePath, raw)
	// extra guard: resolved path must still be under basePath
	if !strings.HasPrefix(full, h.basePath+string(filepath.Separator)) && full != h.basePath {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return "", false
	}
	return full, true
}

func requireKey(w http.ResponseWriter, key string) bool {
	if strings.TrimSpace(key) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return false
	}
	return true
}

// ── JSON handlers ─────────────────────────────────────────────────────────────

func (h *FileFormatJYTHandlers) handleJSONArrayPush(w http.ResponseWriter, r *http.Request) {
	var req ffArrayPushReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.JSONArrayPush(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleJSONDeleteKey(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.JSONDeleteKey(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleJSONListKeys(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.JSONListKeys(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleJSONSchema(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.JSONSchema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── YAML handlers ─────────────────────────────────────────────────────────────

func (h *FileFormatJYTHandlers) handleYAMLAddComment(w http.ResponseWriter, r *http.Request) {
	var req ffCommentReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.YAMLAddComment(fp, req.Key, req.Comment)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleYAMLDeleteKey(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.YAMLDeleteKey(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleYAMLListKeys(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.YAMLListKeys(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleYAMLSchema(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.YAMLSchema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleYAMLSearch(w http.ResponseWriter, r *http.Request) {
	var req ffSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.YAMLSearch(fp, req.Pattern)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── TOML handlers ─────────────────────────────────────────────────────────────

func (h *FileFormatJYTHandlers) handleTOMLGet(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.TOMLGet(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleTOMLSet(w http.ResponseWriter, r *http.Request) {
	var req ffSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.TOMLSet(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleTOMLDeleteKey(w http.ResponseWriter, r *http.Request) {
	var req ffKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	if !requireKey(w, req.Key) {
		return
	}
	result, err := fileformat.TOMLDeleteKey(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleTOMLListKeys(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.TOMLListKeys(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleTOMLSchema(w http.ResponseWriter, r *http.Request) {
	var req ffFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.TOMLSchema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *FileFormatJYTHandlers) handleTOMLSearch(w http.ResponseWriter, r *http.Request) {
	var req ffSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFF(w, req.FilePath)
	if !ok {
		return
	}
	result, err := fileformat.TOMLSearch(fp, req.Pattern)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
