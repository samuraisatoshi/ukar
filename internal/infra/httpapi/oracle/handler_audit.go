// Package oracle — handler_audit.go
// HTTP handler for oracle.audit (CD-1062): lints oracle guide files against the
// vector-search-first schema and returns a structured violation report.
package oracle

import (
	"net/http"

	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleAuditHandlers wires oracle.audit into the HTTP mux.
type OracleAuditHandlers struct {
	svc *oracleapp.AuditService
}

// NewOracleAuditHandlers returns handlers backed by an AuditService targeting guidesDir.
// Pass an empty string to use the default path resolution (UKAR_ORACLE_GUIDES_PATH or
// docs/oracle-guides/ relative to cwd).
func NewOracleAuditHandlers(guidesDir string) *OracleAuditHandlers {
	return &OracleAuditHandlers{svc: oracleapp.NewAuditService(guidesDir)}
}

// Register attaches oracle.audit to mux.
func (h *OracleAuditHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.audit", h.handleAudit)
}

type auditReq struct {
	GuidesDir string `json:"guides_dir,omitempty"`
}

func (h *OracleAuditHandlers) handleAudit(w http.ResponseWriter, r *http.Request) {
	var req auditReq
	_ = httputil.DecodeJSON(w, r, &req) // optional body — ignore decode errors

	svc := h.svc
	if req.GuidesDir != "" {
		svc = oracleapp.NewAuditService(req.GuidesDir)
	}

	report, err := svc.Audit()
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}
