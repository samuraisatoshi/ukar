// Package oracle — handler_health.go
// HTTP handler for oracle.health (CD-1064): parity check between oracle guide
// files on disk and chunks indexed in the RAG oracle namespace.
package oracle

import (
	"net/http"

	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleHealthHandlers wires oracle.health into the HTTP mux.
type OracleHealthHandlers struct {
	svc *oracleapp.HealthService
}

// NewOracleHealthHandlers returns handlers backed by the given HealthService.
func NewOracleHealthHandlers(svc *oracleapp.HealthService) *OracleHealthHandlers {
	return &OracleHealthHandlers{svc: svc}
}

// Register attaches oracle.health to mux.
func (h *OracleHealthHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.health", h.handleHealth)
}

func (h *OracleHealthHandlers) handleHealth(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.Check(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}
