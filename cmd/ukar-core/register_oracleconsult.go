package main

import (
	"net/http"

	oraclemissapp "github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	"github.com/samuraisatoshi/ukar/internal/app/oracleconsult"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// oracleConsultWorkspaceDeps carries the workspace-scoped collaborators
// registerOracleConsult needs but that are only constructed inside
// registerWorkspace (kbSvc, tipSvc) and, most importantly, the SAME
// *oraclemiss.MissRecorder instance rag.oracle-search itself wires
// (CD-ORACLE-MISS-TELEMETRY) — never a second instance, which would
// duplicate miss telemetry writes/connections against the same table.
type oracleConsultWorkspaceDeps struct {
	KB   oracleconsult.KBSearcher
	Tip  oracleconsult.TipSearcher
	Miss *oraclemissapp.MissRecorder
}

// registerOracleConsult wires POST /tools/oracle.consult (CT-CONSULT-3). It
// runs after both registerWorkspace and registerKanban in main.go so it can
// reuse their already-constructed collaborators (ws and kanbanNextStep)
// instead of standing up new ones. deps.ragSvc doubles as both the
// OracleSearcher (SearchOracle, the same method rag.oracle-search itself
// calls) and, via the thin adapter in oracle_consult_tool_advisor.go, the
// ToolAdvisor miss-fallback/enrichment source (the same RAGService.Search
// tool-advisor itself calls).
func registerOracleConsult(deps coreDeps, mux *http.ServeMux, ws oracleConsultWorkspaceDeps, kanbanNextStep oracleconsult.CardNextStepper) {
	toolAdvisor := httpapi.NewOracleConsultToolAdvisorAdapter(deps.ragSvc)
	svc := oracleconsult.NewConsultService(deps.ragSvc, ws.KB, ws.Tip, toolAdvisor, kanbanNextStep, ws.Miss, 0)
	httpapi.NewOracleConsultHandlers(svc).Register(mux)
}
