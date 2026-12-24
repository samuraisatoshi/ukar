package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/sdd"
)

// SddDeps bundles dependencies for SddHandlers.
type SddDeps struct{}

// SddHandlers dispatches POST /tools/sdd.* requests.
type SddHandlers struct{}

// NewSddHandlers constructs SddHandlers.
func NewSddHandlers() *SddHandlers { return &SddHandlers{} }

// Register attaches every sdd tool endpoint to mux.
func (h *SddHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/sdd.code-scaffold", h.handleCodeScaffold)
	mux.HandleFunc("POST /tools/sdd.spec-scaffold", h.handleSpecScaffold)
	mux.HandleFunc("POST /tools/sdd.test-scaffold", h.handleTestScaffold)
}

type sddRequest struct {
	Title      string `json:"title"`
	Components string `json:"components"`
	Interfaces string `json:"interfaces"`
	DataModels string `json:"dataModels"`
}

func (r *sddRequest) toDocument() sdd.SDDDocument {
	return sdd.SDDDocument{
		Title:      r.Title,
		Components: r.Components,
		Interfaces: r.Interfaces,
		DataModels: r.DataModels,
	}
}

type sddResponse struct {
	Scaffold string `json:"scaffold"`
}

func (h *SddHandlers) handleCodeScaffold(w http.ResponseWriter, r *http.Request) {
	var req sddRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	scaffold := sdd.CodeScaffold(req.toDocument())
	httputil.WriteJSON(w, http.StatusOK, sddResponse{Scaffold: scaffold})
}

func (h *SddHandlers) handleSpecScaffold(w http.ResponseWriter, r *http.Request) {
	var req sddRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	scaffold := sdd.SpecScaffold(req.toDocument())
	httputil.WriteJSON(w, http.StatusOK, sddResponse{Scaffold: scaffold})
}

func (h *SddHandlers) handleTestScaffold(w http.ResponseWriter, r *http.Request) {
	var req sddRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	scaffold := sdd.TestScaffold(req.toDocument())
	httputil.WriteJSON(w, http.StatusOK, sddResponse{Scaffold: scaffold})
}
