package main

import (
	"net/http"

	toolerrorapp "github.com/samuraisatoshi/ukar/internal/app/toolerror"
	oraclehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/oracle"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerToolErrorReport wires oracle.tool-error-report (CD-ORACLE-ERROR-CONSULT).
// Instantiates its own PgToolErrorRepo — a thin pool-only struct with no
// construction side effects (unlike sessionqa's repo), so a second instance
// alongside main.go's middleware recorder is free, not a real duplication.
func registerToolErrorReport(deps coreDeps, mux *http.ServeMux) {
	repo := postgres.NewPgToolErrorRepo(deps.pool)
	svc := toolerrorapp.NewReportService(repo)
	oraclehttp.NewToolErrorReportHandlers(svc).Register(mux)
}
