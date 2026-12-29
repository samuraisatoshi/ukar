// Command ukar-core is the Go core of the Ukar (UKAR)
// platform: the LLM-agnostic, cross-platform engine behind the thin MCP layer.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app"
	"github.com/samuraisatoshi/ukar/internal/app/toolerror"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// version is the build version, overridden via -ldflags "-X main.version=<v>".
var version = "dev"

func main() {
	if versionRequested(os.Args[1:]) {
		fmt.Println(version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		os.Exit(runSetup())
	}
	if len(os.Args) > 1 && os.Args[1] == "service" {
		os.Exit(runService(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "secsurf-baseline" { // CD-SECSURF-FIREBASE-PR-GATE
		os.Exit(runSecSurfBaseline(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "api-key" {
		os.Exit(runAPIKey(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "stack-verify" {
		os.Exit(runStackVerify(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "decision-trail" {
		os.Exit(runDecisionTrail(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "remote-probe" {
		os.Exit(runRemoteProbe(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "preflight" {
		os.Exit(runPreflight(os.Args[2:]))
	}

	// Apply ~/.ukar/config.yaml values to the environment (e.g. UKAR_PG_DSN)
	// for keys not already set. This makes the setup wizard sufficient to
	// start the server without exporting env vars manually.
	bootstrapGlobalConfig()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	deps := buildCoreDeps(ctx, logger)
	defer deps.pool.Close()
	if deps.indexPool != nil && deps.indexPool != deps.pool {
		defer deps.indexPool.Close()
	}
	defer deps.swarmBaseEmitter.Close()
	if deps.mans != nil {
		defer func() { _ = deps.mans.Close() }()
	}

	var kbPriorsLoader httpapi.KBVocabPriorsLoader
	var oracleConsultDeps oracleConsultWorkspaceDeps
	// canonicalizeWorkspace backs the X-Ukar-Workspace header-canonicalization
	// middleware (CD-UKAR-WS-ID-NORMALIZATION): rewrites a mis-cased incoming
	// identity (roster alias, stale UKAR_WORKSPACE_ID env var) to its stored
	// canonical casing BEFORE any handler — kanban, cardtask, roadmap, etc. —
	// resolves it, so no per-handler effectiveWS copy needs its own fix.
	canonicalizeWorkspace := func(ctx context.Context, raw string) (string, bool) {
		return deps.wsRepo.ResolveCanonicalID(ctx, raw)
	}
	// CD-UKAR-RECEIPT-REFERENCE-CONTRACT: one artifact store per process; pass artStore to any register_* that must Put.
	artStore := openArtifactStore(ctx, deps.logger)
	deps.refs = buildRefRegistry(deps, artStore) // one registry: ref.read and rag.snippet share it
	// CD-MCP-04: load embedded MCP catalog and native Go ToolPolicy once at boot.
	deps.mcpCatalog, deps.mcpPolicy = buildMCPCatalogAndPolicy(deps, artStore)
	srv := app.NewServer(deps.addr, version, deps.token, canonicalizeWorkspace, func(mux *http.ServeMux) {
		kbPriorsLoader, oracleConsultDeps = registerWorkspace(deps, mux)
		dd := registerData(ctx, deps, mux)
		govSvc := registerKanban(deps, dd, mux)
		registerContract(deps, mux)
		registerInfra(ctx, deps, mux)
		registerSystem(deps, mux)
		registerCode(deps, mux)
		registerICG(ctx, deps, mux)
		// CT-CONSULT-3: wired last so it can reuse registerWorkspace's and
		// registerKanban's already-constructed collaborators (kbSvc, tipSvc,
		// the CD-ORACLE-MISS-TELEMETRY MissRecorder, and govSvc) verbatim.
		registerOracleConsult(deps, mux, oracleConsultDeps, govSvc)
		// GF-T04: guide-draft factory HTTP surface (oracle.guide-factory-*).
		registerGuideFactory(deps, mux)
		// CD-ORACLE-DIGEST-GENERATOR: oracle.digest-generate.
		registerOracleDigest(deps, mux)
		// CD-ORACLE-STALENESS-WATCH-T03: oracle.stale-mark/-resolve/-report.
		registerOracleStale(deps, mux)
		// CD-ORACLE-ERROR-CONSULT-T02: oracle.tool-error-report.
		registerToolErrorReport(deps, mux)

		// CD-UKAR-RECEIPT-REFERENCE-CONTRACT: POST /tools/ref.read over deps.refs, POST /tools/ref.put over artStore.
		registerRef(deps, mux, artStore)
		// CD-SECSURF-EVALUATOR: POST /tools/security.surface-check.
		secSurfSvc := registerSecSurf(deps, mux)
		// CD-RELGOV-02: POST /tools/release.preflight and /tools/release.policy-check.
		registerReleaseGov(deps, mux, secSurfSvc)
		// CD-MCP-03: POST /tools/security.api-key-{create,list,revoke}.
		httpapi.NewAPIKeyHandlers(deps.apiKeySvc).Register(mux)
		// CD-MCP-04: POST/GET/DELETE /mcp/{profile}.
		registerMCPHTTP(deps, mux, deps.mcpCatalog, deps.mcpPolicy, canonicalizeWorkspace)
	}, deps.authOpts...)
	// CD-932: wrap handler with KB hint middleware (error-triggered kb_search).
	srv.Handler = httpapi.NewKBHintMiddleware(srv.Handler, deps.ragSvc, deps.workspaceID, "config/kb-error-patterns.yaml")
	// CD-933: vocabulary tracking middleware (progressive re-query).
	srv.Handler = httpapi.NewVocabularyMiddleware(srv.Handler, kbPriorsLoader, deps.workspaceID)
	// CD-ORACLE-ERROR-CONSULT: capture every /tools/* 4xx/5xx into
	// tool_execution_errors, feeding oracle.tool-error-report.
	toolErrorRecorder := toolerror.NewRecorder(postgres.NewPgToolErrorRepo(deps.pool))
	srv.Handler = httpapi.NewToolErrorMiddleware(srv.Handler, toolErrorRecorder)
	// CD-SEC-LOOPBACK-API-HOST-ORIGIN-GUARD: refuse callers that are not the user's own (vault 11-Domain-Reference/Loopback-API-Guard.md);
	// outside the tool-error recorder, recovery outermost, before startUnixListener serves srv.Handler.
	srv.Handler = wrapEdge(srv.Handler, deps.addr, logger)
	// CD-GROOMING-VALIDATE-WRITE-DEADLINE: slow model-backed routes get their own response budget.
	// Outermost, so it holds the connection's own writer (vault 12-Scope-Docs/CD-GROOMING-VALIDATE-WRITE-DEADLINE.md).
	srv.Handler = httpapi.NewResponseBudgetMiddleware(srv.Handler, httpapi.ModelBackedRouteBudgets())
	// CD-UKAR-RECEIPT-REFERENCE-CONTRACT: X-Ukar-Wire: v1 on every response, guard refusals and budget timeouts included.
	srv.Handler = httpapi.WithWireHeader(srv.Handler)

	// CD-1277: authenticated local channel — serve the same handler over a Unix
	// domain socket so local peers carry kernel-verified credentials (peercred).
	// Best-effort; the TCP loopback bind below stays the primary transport.
	udsCleanup := startUnixListener(srv, udsPath(), logger)
	defer udsCleanup()

	// CD-1275: opt-in mTLS for cross-IP binds. Unset env → nil → plain TCP
	// (unchanged). A partial/invalid config fails fast rather than downgrading.
	tlsCfg, tlsErr := app.TLSConfigFromEnv()
	if tlsErr != nil {
		logger.Error("mTLS config invalid", "err", tlsErr)
		os.Exit(1)
	}
	if tlsCfg != nil {
		srv.TLSConfig = tlsCfg
	}

	go func() {
		logger.Info("ukar-core starting", "version", version, "addr", deps.addr, "auth", deps.token != "", "mtls", tlsCfg != nil)
		var serveErr error
		if tlsCfg != nil {
			// Certs are already in srv.TLSConfig — empty file args use them.
			serveErr = srv.ListenAndServeTLS("", "")
		} else {
			serveErr = srv.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			logger.Error("server error", "err", serveErr)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	stop()

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	logger.Info("stopped")
}
