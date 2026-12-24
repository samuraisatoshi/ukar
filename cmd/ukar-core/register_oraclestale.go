package main

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/oraclestale"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerOracleStale wires the 3 oracle.stale-* endpoints (EP-106 Wave 4,
// CD-ORACLE-STALENESS-WATCH-T03): PgOracleGuideStatusRepo (migration 0124)
// against deps.pool, and a fresh postgres.NewOracleGuideRelatedToolsLister(deps.pool)
// instance — NOT shared with the one registerData wires for
// oracle.coverage-audit, since the lister is stateless and safe to
// construct twice (unlike the Ollama client GF-T04 reuses).
func registerOracleStale(deps coreDeps, mux *http.ServeMux) {
	store := postgres.NewPgOracleGuideStatusRepo(deps.pool)
	guides := postgres.NewOracleGuideRelatedToolsLister(deps.pool)

	tracker := oraclestale.NewStatusTracker(store, guides)
	report := oraclestale.NewStaleReportService(tracker, guides)

	httpapi.NewOracleStaleHandlers(tracker, report).Register(mux)
}
