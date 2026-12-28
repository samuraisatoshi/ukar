package main

import (
	"net/http"
	"strings"

	appcfg "github.com/samuraisatoshi/ukar/internal/app/ukarconfig"
	whapp "github.com/samuraisatoshi/ukar/internal/app/workspacehealth"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	infraukarconfig "github.com/samuraisatoshi/ukar/internal/infra/ukarconfig"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	infrapty "github.com/samuraisatoshi/ukar/internal/infra/pty"
)

func registerSystem(deps coreDeps, mux *http.ServeMux) {
	pool := deps.pool

	// PTY sessions (EP-047)
	ptySessionMgr := infrapty.NewInMemorySessionManager()
	ptySummarizer := infrapty.NewPTYSummarizer()
	if name, _, ok := infselect.ActiveProviderName(); ok && !strings.EqualFold(name, "ollama") {
		if inf := infselect.SelectRoleOrNil(domaininference.RoleSummary); inf != nil {
			ptySummarizer = infrapty.NewInferencePTYSummarizer(inf)
		} else if inf := infselect.SelectCompleterOrNil(); inf != nil {
			ptySummarizer = infrapty.NewInferencePTYSummarizer(inf)
		}
	}
	syshttp.NewPtySessionHandlers(ptySessionMgr, ptySummarizer).Register(mux)
	registerTerminal(deps, mux, ptySessionMgr)
	syshttp.NewAsyncBashHandlers(deps.asyncBashSvc, deps.workspaceID).Register(mux)

	// Workspace health (EP-041)
	wsHealthRepo := postgres.NewPgWorkspaceHealthRepo(pool)
	wsCBRepo := postgres.NewPgCircuitBreakerRepo(pool)
	wsDegradationRepo := postgres.NewPgDegradationRepo(pool)
	wsHealthSvc := whapp.NewHealthService(wsHealthRepo, wsCBRepo, wsDegradationRepo)
	wshttp.NewWorkspaceHealthHandlers(wsHealthSvc).Register(mux)

	// UKAR config (EP-049)
	cfgSvc, cfgErr := appcfg.NewConfigService(infraukarconfig.NewYAMLConfigRepo("config/ukar.yaml"))
	if cfgErr != nil {
		deps.logger.Warn("config load failed, using defaults", "err", cfgErr)
		cfgSvc, _ = appcfg.NewConfigService(infraukarconfig.NewYAMLConfigRepo("/dev/null"))
	}
	syshttp.NewUkarConfigHandlers(cfgSvc).Register(mux)
	syshttp.NewAIConfigHandlers(aiConfigAdapter{}).Register(mux)

	// Domain handlers (all from domain_handlers.go)
	domH := buildDomainHandlers(deps)
	domH.handoff.Register(mux)
	domH.lsp.Register(mux)
	domH.agentops.Register(mux)
	domH.pipeline.Register(mux)
	domH.gate.Register(mux)
	domH.gradle.Register(mux)
	domH.fileFormatJYT.Register(mux)
	domH.fileFormatXP.Register(mux)
	domH.fileManagerRead.Register(mux)
	domH.fileManagerWrite.Register(mux)
	domH.worktree.Register(mux)
	domH.gitstate.Register(mux)
	domH.contextOwnership.Register(mux)
	domH.dataCsv.Register(mux)
	domH.workspaceReset.Register(mux)
	domH.recoveryMode.Register(mux)
	domH.deployContainer.Register(mux)
	domH.think.Register(mux)
	domH.bashAnalyze.Register(mux)
	domH.healthcheck.Register(mux)
	domH.bootstrap.Register(mux)
	domH.dataYAMLJSON.Register(mux)

	// Runbooks (EP-116): human-executed command-sequence registry.
	registerRunbook(deps, mux)

	// doc_summarize (CD-DOC-SUMMARIZE-TOOL-D1).
	registerDocSummary(deps, mux)

	// memory.audit and memory.index-rebuild (CD-MEMORY-MCP-TOOL-D1).
	registerMemory(deps, mux)
}
