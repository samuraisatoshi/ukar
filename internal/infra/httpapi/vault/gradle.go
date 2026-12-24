package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/gradle"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
)

// GradleHandlers dispatches POST /tools/gradle.* requests.
// All operations are stateless filesystem calls; no repository wrapper required.
type GradleHandlers struct {
	basePath      string
	groupResolver GroupRootsResolver // nil → confine to basePath (GRADLE_BASE_PATH)
}

// NewGradleHandlers constructs GradleHandlers.
// basePath is the root under which gradle files are resolved; must not be empty.
func NewGradleHandlers(basePath string) *GradleHandlers {
	return &GradleHandlers{basePath: basePath}
}

// WithGroupRoots wires the group-aware roots resolver (CD-FSGRP-A3): gradle ops
// then confine to the caller's workspace group instead of a single base. Returns
// the handler for chaining. nil leaves the GRADLE_BASE_PATH-only behaviour.
func (h *GradleHandlers) WithGroupRoots(g GroupRootsResolver) *GradleHandlers {
	h.groupResolver = g
	return h
}

// Register attaches every gradle endpoint to mux.
func (h *GradleHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/gradle.get", h.handleGet)
	mux.HandleFunc("POST /tools/gradle.set", h.handleSet)
	mux.HandleFunc("POST /tools/gradle.search", h.handleSearch)
	mux.HandleFunc("POST /tools/gradle.list-deps", h.handleListDeps)
	mux.HandleFunc("POST /tools/gradle.schema", h.handleSchema)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type gradleFileReq struct {
	FilePath string `json:"file_path"`
}

type gradleGetReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
}

type gradleSetReq struct {
	FilePath string `json:"file_path"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

type gradleSearchReq struct {
	FilePath string `json:"file_path"`
	Pattern  string `json:"pattern"`
}

// ── Handlers ──────────────────────────────────────────────────────────

// rootsFor resolves the group roots for a request (header X-Ukar-Workspace →
// GroupRootsResolver), falling back to the single GRADLE_BASE_PATH root.
func (h *GradleHandlers) rootsFor(r *http.Request) []string {
	if h.groupResolver != nil {
		if wsID := r.Header.Get("X-Ukar-Workspace"); wsID != "" {
			if roots, err := h.groupResolver.RootsForWorkspace(r.Context(), wsID); err == nil && len(roots) > 0 {
				return roots
			}
		}
	}
	return []string{h.basePath}
}

// safeFilePath confines raw to the caller's group roots via pathsafe.ConfineToGroup
// (CD-FSGRP-A3). This is the fix for the EP-122 gradle traversal: previously the
// path was returned unconfined (only a textual ".." reject), so any absolute path
// was reachable. Now it must resolve inside a group root (or GRADLE_BASE_PATH).
func (h *GradleHandlers) safeFilePath(r *http.Request, w http.ResponseWriter, raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return "", false
	}
	abs, err := fsconfine.Resolve(h.rootsFor(r), raw)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return "", false
	}
	return abs, true
}

func (h *GradleHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req gradleGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFilePath(r, w, req.FilePath)
	if !ok {
		return
	}
	if strings.TrimSpace(req.Key) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	result, err := gradle.Get(fp, req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *GradleHandlers) handleSet(w http.ResponseWriter, r *http.Request) {
	var req gradleSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFilePath(r, w, req.FilePath)
	if !ok {
		return
	}
	if strings.TrimSpace(req.Key) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	result, err := gradle.Set(fp, req.Key, req.Value)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *GradleHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req gradleSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFilePath(r, w, req.FilePath)
	if !ok {
		return
	}
	result, err := gradle.Search(fp, req.Pattern)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *GradleHandlers) handleListDeps(w http.ResponseWriter, r *http.Request) {
	var req gradleFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFilePath(r, w, req.FilePath)
	if !ok {
		return
	}
	result, err := gradle.ListDeps(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *GradleHandlers) handleSchema(w http.ResponseWriter, r *http.Request) {
	var req gradleFileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	fp, ok := h.safeFilePath(r, w, req.FilePath)
	if !ok {
		return
	}
	result, err := gradle.Schema(fp)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
