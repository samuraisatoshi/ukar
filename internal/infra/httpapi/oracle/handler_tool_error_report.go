// Package oracle — handler_tool_error_report.go
// HTTP handler for oracle.tool-error-report (CD-ORACLE-ERROR-CONSULT):
// aggregates recorded tool-execution errors (ToolErrorMiddleware) by
// tool_name/status_code — the prioritized-by-frequency failing-tools queue,
// paralleling oracle.gaps-report's role for search misses.
package oracle

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ToolErrorReportHandlers wires oracle.tool-error-report into the mux.
type ToolErrorReportHandlers struct {
	svc *toolerror.ReportService
}

// NewToolErrorReportHandlers returns handlers backed by svc.
func NewToolErrorReportHandlers(svc *toolerror.ReportService) *ToolErrorReportHandlers {
	return &ToolErrorReportHandlers{svc: svc}
}

// Register attaches oracle.tool-error-report to mux.
func (h *ToolErrorReportHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.tool-error-report", h.handleReport)
}

func (h *ToolErrorReportHandlers) handleReport(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.Report(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}
