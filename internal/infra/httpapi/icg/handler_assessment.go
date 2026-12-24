package icghttp

import (
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ─── icg.assess-schedule ─────────────────────────────────────────────────────

type assessScheduleReq struct {
	Env             string `json:"env"`
	IntervalMinutes int    `json:"interval_minutes"`
	AutoDiscover    bool   `json:"auto_discover"`
	WorkspaceID     string `json:"workspace_id"`
}

func (h *ICGHandlers) handleAssessSchedule(w http.ResponseWriter, r *http.Request) {
	var req assessScheduleReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" || req.IntervalMinutes <= 0 {
		httputil.WriteError(w, http.StatusBadRequest, "env and interval_minutes (>0) are required")
		return
	}
	a, err := h.svc.ScheduleAssessment(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env, req.IntervalMinutes, req.AutoDiscover)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, a)
}

// ─── icg.assess-status ───────────────────────────────────────────────────────

type assessStatusReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleAssessStatus(w http.ResponseWriter, r *http.Request) {
	var req assessStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	a, err := h.svc.AssessmentStatus(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env)
	if err != nil {
		if errors.Is(err, icg.ErrAssessmentNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, a)
}
