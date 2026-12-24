package httpapi

import (
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/oracleconsult"
)

// OracleConsultHandlers dispatches POST /tools/oracle.consult (CT-CONSULT-3).
// It is a thin HTTP adapter over oracleconsult.ConsultService — the
// deterministic "what should a lost agent do next?" wizard documented on
// that type. This handler performs no orchestration of its own: it only
// decodes the request, calls Consult, and serializes the response, exactly
// like every other handler in this package (see tool_advisor.go).
type OracleConsultHandlers struct {
	svc *oracleconsult.ConsultService
}

// NewOracleConsultHandlers constructs OracleConsultHandlers backed by svc.
func NewOracleConsultHandlers(svc *oracleconsult.ConsultService) *OracleConsultHandlers {
	return &OracleConsultHandlers{svc: svc}
}

// Register attaches the oracle.consult endpoint to mux.
func (h *OracleConsultHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.consult", h.handleConsult)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type oracleConsultReq struct {
	Intent      string `json:"intent"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *OracleConsultHandlers) handleConsult(w http.ResponseWriter, r *http.Request) {
	var req oracleConsultReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Intent) == "" {
		writeError(w, http.StatusBadRequest, "intent is required")
		return
	}

	resp, err := h.svc.Consult(r.Context(), oracleconsult.ConsultRequest{
		Intent:      req.Intent,
		WorkspaceID: req.WorkspaceID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
