// Package wshttp — skilltelemetry.go
// HTTP handlers for skilltelemetry.record-invocation and
// skilltelemetry.efficacy-report (CD-SKILLTELEMETRY-MCP-REPORT, 2nd half of
// EP-SKILL-USAGE-FEEDBACK). Thin: all logic lives in
// skilltelemetryapp.TelemetryService; this file only decodes/encodes JSON.
//
// Write-side note (fonte A, prioritaria): the skilltelemetry_record-invocation
// call for Claude Code sessions is driven by a client-side hook
// (scripts/hooks/ukar-skill-telemetry.js) that detects a `<command-name>` in
// the user's prompt text and POSTs here directly — see that file for the
// detection logic. Fonte B (host-neutral fallback), for hosts that do not
// support hooks, is documented but NOT implemented by this card: a
// host-neutral command's own body MUST call this tool as its first step,
// since hooks are not a universal mechanism across MCP hosts.
package wshttp

import (
	"net/http"
	"time"

	stapp "github.com/samuraisatoshi/ukar/internal/app/skilltelemetry"
)

// SkillTelemetryHandlers dispatches skilltelemetry.* endpoints.
type SkillTelemetryHandlers struct{ svc *stapp.TelemetryService }

// NewSkillTelemetryHandlers constructs the handler.
func NewSkillTelemetryHandlers(svc *stapp.TelemetryService) *SkillTelemetryHandlers {
	return &SkillTelemetryHandlers{svc: svc}
}

// Register attaches the two skilltelemetry endpoints to mux.
func (h *SkillTelemetryHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/skilltelemetry.record-invocation", h.handleRecordInvocation)
	mux.HandleFunc("POST /tools/skilltelemetry.efficacy-report", h.handleEfficacyReport)
}

// ── DTOs ───────────────────────────────────────────────────────────────────────────

type recordInvocationReq struct {
	WorkspaceID string `json:"workspace_id"`
	SkillName   string `json:"skill_name"`
	CardID      string `json:"card_id"`
	CardTaskID  string `json:"card_task_id"`
}

type efficacyReportReq struct {
	WorkspaceID string `json:"workspace_id"`
	// Since/Until are RFC3339 timestamps bounding the half-open window
	// [since, until). WindowDays is a convenience alternative to Since:
	// since = until - window_days. Since takes precedence over WindowDays
	// when both are given. With none given, the window defaults to the
	// trailing 30 days ending now.
	Since      string `json:"since"`
	Until      string `json:"until"`
	WindowDays int    `json:"window_days"`
}

type skillEfficacyResp struct {
	SkillName   string  `json:"skill_name"`
	Total       int     `json:"total"`
	Success     int     `json:"success"`
	Failure     int     `json:"failure"`
	SuccessRate float64 `json:"success_rate"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────────────

func (h *SkillTelemetryHandlers) handleRecordInvocation(w http.ResponseWriter, r *http.Request) {
	var req recordInvocationReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.SkillName == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and skill_name are required")
		return
	}
	inv, err := h.svc.RecordInvocation(r.Context(), req.WorkspaceID, req.SkillName, req.CardID, req.CardTaskID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": inv.ID})
}

func (h *SkillTelemetryHandlers) handleEfficacyReport(w http.ResponseWriter, r *http.Request) {
	var req efficacyReportReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	until := time.Now().UTC()
	if req.Until != "" {
		t, err := time.Parse(time.RFC3339, req.Until)
		if err != nil {
			writeError(w, http.StatusBadRequest, "until must be RFC3339")
			return
		}
		until = t
	}

	var since time.Time
	switch {
	case req.Since != "":
		t, err := time.Parse(time.RFC3339, req.Since)
		if err != nil {
			writeError(w, http.StatusBadRequest, "since must be RFC3339")
			return
		}
		since = t
	case req.WindowDays > 0:
		since = until.AddDate(0, 0, -req.WindowDays)
	default:
		since = until.AddDate(0, 0, -30)
	}
	if !since.Before(until) {
		writeError(w, http.StatusBadRequest, "since must be before until")
		return
	}

	summaries, err := h.svc.EfficacyReport(r.Context(), req.WorkspaceID, since, until)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := make([]skillEfficacyResp, 0, len(summaries))
	for _, s := range summaries {
		resp = append(resp, skillEfficacyResp{
			SkillName:   s.SkillName,
			Total:       s.Total,
			Success:     s.Success,
			Failure:     s.Failure,
			SuccessRate: s.SuccessRate,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": resp})
}
