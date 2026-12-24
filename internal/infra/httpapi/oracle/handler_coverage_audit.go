// Package oracle — handler_coverage_audit.go
// HTTP handler for oracle.coverage-audit (CD-ORACLE-COVERAGE-AUDIT /
// CT-ORAAUDIT-1): set-diff between MCP tools actually exposed and the tools
// documented in indexed oracle guides.
package oracle

import (
	"context"
	"net/http"
	"sort"
	"strings"

	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/app/oracleaudit"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleCoverageAuditHandlers wires oracle.coverage-audit into the mux.
type OracleCoverageAuditHandlers struct {
	audit *oracleaudit.CoverageAudit
}

// NewOracleCoverageAuditHandlers returns handlers backed by audit.
func NewOracleCoverageAuditHandlers(audit *oracleaudit.CoverageAudit) *OracleCoverageAuditHandlers {
	return &OracleCoverageAuditHandlers{audit: audit}
}

// Register attaches oracle.coverage-audit to mux.
func (h *OracleCoverageAuditHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.coverage-audit", h.handleCoverageAudit)
}

func (h *OracleCoverageAuditHandlers) handleCoverageAudit(w http.ResponseWriter, r *http.Request) {
	report, err := h.audit.Audit(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

// AuditViolationsAdapter adapts *oracleapp.AuditService (CD-1062, read-only
// schema lint) to oracleaudit.GuideViolationsSource: any guide with at least
// one violation is a guide oracle.reindex's readValidGuides skips entirely,
// i.e. a guide currently outside the RAG index.
type AuditViolationsAdapter struct {
	svc *oracleapp.AuditService
}

// NewAuditViolationsAdapter wraps svc.
func NewAuditViolationsAdapter(svc *oracleapp.AuditService) AuditViolationsAdapter {
	return AuditViolationsAdapter{svc: svc}
}

// ListViolatingGuides returns the distinct, sorted set of guide names
// (source_guide form, no .md suffix) carrying at least one schema violation.
func (a AuditViolationsAdapter) ListViolatingGuides(ctx context.Context) ([]string, error) {
	report, err := a.svc.Audit()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var files []string
	for _, v := range report.Violations {
		f := strings.TrimSuffix(v.File, ".md")
		if !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files, nil
}
