// Package oracle — handler_gaps_report.go
// HTTP handler for oracle.gaps-report (CD-ORACLE-MISS-TELEMETRY /
// CT-ORAMISS-1): aggregates recorded oracle-search misses into similarity
// clusters — the prioritized documentation-gap queue.
package oracle

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleGapsReportHandlers wires oracle.gaps-report into the mux.
type OracleGapsReportHandlers struct {
	svc *oraclemiss.GapsReportService
}

// NewOracleGapsReportHandlers returns handlers backed by svc.
func NewOracleGapsReportHandlers(svc *oraclemiss.GapsReportService) *OracleGapsReportHandlers {
	return &OracleGapsReportHandlers{svc: svc}
}

// Register attaches oracle.gaps-report to mux.
func (h *OracleGapsReportHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.gaps-report", h.handleGapsReport)
}

func (h *OracleGapsReportHandlers) handleGapsReport(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.Report(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}
