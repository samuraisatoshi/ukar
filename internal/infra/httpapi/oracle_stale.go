package httpapi

import (
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/oraclestale"
)

// OracleStaleHandlers dispatches the oracle.stale-* HTTP surface (EP-106
// Wave 4, CD-ORACLE-STALENESS-WATCH-T03): a thin adapter over
// oraclestale.StatusTracker (mark/resolve) and oraclestale.StaleReportService
// (report) — no orchestration logic lives here, exactly like every other
// handler in this package (see oracle_consult.go).
//
// oracle.stale-mark is an INTERNAL endpoint: it is called by the
// scripts/oracle-stale-mark standalone program, itself triggered by a
// commit hook (out of scope for this package — see tracker.go's doc
// comment), never by an agent through MCP. It is intentionally NOT exposed
// as an MCP tool.
type OracleStaleHandlers struct {
	tracker *oraclestale.StatusTracker
	report  *oraclestale.StaleReportService
}

// NewOracleStaleHandlers constructs OracleStaleHandlers backed by tracker
// (mark/resolve) and report (the read-side aggregate over the same tracker).
func NewOracleStaleHandlers(tracker *oraclestale.StatusTracker, report *oraclestale.StaleReportService) *OracleStaleHandlers {
	return &OracleStaleHandlers{tracker: tracker, report: report}
}

// Register attaches the 3 oracle.stale-* endpoints to mux.
func (h *OracleStaleHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.stale-mark", h.handleMark)
	mux.HandleFunc("POST /tools/oracle.stale-resolve", h.handleResolve)
	mux.HandleFunc("GET /tools/oracle.stale-report", h.handleReport)
}

// ── DTOs ───────────────────────────────────────────────────────────────────────────

type oracleStaleMarkReq struct {
	ToolNames []string `json:"tool_names"`
	CommitSHA string   `json:"commit_sha"`
	Files     []string `json:"files"`
}

type oracleStaleResolveReq struct {
	ToolName string `json:"tool_name"`
}

// ── Handlers ───────────────────────────────────────────────────────────────────

func (h *OracleStaleHandlers) handleMark(w http.ResponseWriter, r *http.Request) {
	var req oracleStaleMarkReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.ToolNames) == 0 {
		writeError(w, http.StatusBadRequest, "tool_names is required")
		return
	}
	if err := h.tracker.MarkNeedsReview(r.Context(), req.ToolNames, req.CommitSHA, req.Files); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *OracleStaleHandlers) handleResolve(w http.ResponseWriter, r *http.Request) {
	var req oracleStaleResolveReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ToolName) == "" {
		writeError(w, http.StatusBadRequest, "tool_name is required")
		return
	}
	if err := h.tracker.Resolve(r.Context(), req.ToolName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *OracleStaleHandlers) handleReport(w http.ResponseWriter, r *http.Request) {
	report, err := h.report.Report(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}
