package kbhttp

import (
	"errors"
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DDRHandlers exposes DDR operations as HTTP tool endpoints.
type DDRHandlers struct{ svc *kbapp.DDRService }

// NewDDRHandlers wires a DDRHandlers from a DDRService.
func NewDDRHandlers(svc *kbapp.DDRService) *DDRHandlers {
	return &DDRHandlers{svc: svc}
}

// Register attaches DDR endpoints to mux.
func (h *DDRHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ddr.record", h.handleRecord)
	mux.HandleFunc("POST /tools/ddr.get", h.handleGet)
	mux.HandleFunc("POST /tools/ddr.list", h.handleList)
}

// ── request/response shapes ───────────────────────────────────────────────────

type ddrRecordReq struct {
	WorkspaceID          string   `json:"workspace_id"`
	ID                   string   `json:"id"`
	Title                string   `json:"title"`
	Decision             string   `json:"decision"`
	AlternativesRejected []string `json:"alternatives_rejected"`
	Rationale            string   `json:"rationale"`
	Confidence           float64  `json:"confidence"`
}

type ddrGetReq struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
}

type ddrListReq struct {
	WorkspaceID string `json:"workspace_id"`
}

// ── handlers ─────────────────────────────────────────────────────────────────

func (h *DDRHandlers) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req ddrRecordReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
			req.WorkspaceID = ws
		}
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	alts := req.AlternativesRejected
	if alts == nil {
		alts = []string{}
	}
	d, err := h.svc.Record(r.Context(), kanban.DDR{
		ID:                   req.ID,
		WorkspaceID:          req.WorkspaceID,
		Title:                req.Title,
		Decision:             req.Decision,
		AlternativesRejected: alts,
		Rationale:            req.Rationale,
		Confidence:           req.Confidence,
	})
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *DDRHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req ddrGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.Header.Get("X-Ukar-Workspace")
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	d, err := h.svc.Get(r.Context(), req.ID, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, ddrErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *DDRHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req ddrListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.Header.Get("X-Ukar-Workspace")
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	ddrs, err := h.svc.List(r.Context(), req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ddrs == nil {
		ddrs = []kanban.DDR{}
	}
	httputil.WriteJSON(w, http.StatusOK, ddrs)
}

// ── error mapping ─────────────────────────────────────────────────────────────

func ddrErr(err error) int {
	if errors.Is(err, kanban.ErrNotFound) {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}
