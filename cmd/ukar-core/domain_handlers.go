package main

import (
	"context"
	"os"
	"os/exec"
	"time"

	ctxapp "github.com/samuraisatoshi/ukar/internal/app/context"
	handoffapp "github.com/samuraisatoshi/ukar/internal/app/handoff"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	agentopsdom "github.com/samuraisatoshi/ukar/internal/domain/agentops"
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	handoffdom "github.com/samuraisatoshi/ukar/internal/domain/handoff"
	pipelinedom "github.com/samuraisatoshi/ukar/internal/domain/pipeline"
	agentopsinfra "github.com/samuraisatoshi/ukar/internal/infra/agentops"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	infraextplugin "github.com/samuraisatoshi/ukar/internal/infra/extplugin"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
	handoffinfra "github.com/samuraisatoshi/ukar/internal/infra/handoff"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
	datahttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/data"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	obshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/obs"
	raghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/rag"
	syshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/system"
	vaulthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/vault"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	pipelineinfra "github.com/samuraisatoshi/ukar/internal/infra/pipeline"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	raginfra "github.com/samuraisatoshi/ukar/internal/infra/rag"
)

// domainHandlerSet bundles HTTP handlers backed by pure domain logic and
// local filesystem / in-memory infrastructure.
type domainHandlerSet struct {
	handoff          *vaulthttp.HandoffHandlers
	lsp              *raghttp.LspHandlers
	agentops         *agentshttp.AgentopsHandlers
	pipeline         *obshttp.PipelineHandlers
	gate             *kbhttp.GateHandlers
	gradle           *vaulthttp.GradleHandlers
	fileFormatJYT    *vaulthttp.FileFormatJYTHandlers
	fileFormatXP     *vaulthttp.FileFormatXPHandlers
	fileManagerRead  *vaulthttp.FileManagerReadHandlers
	fileManagerWrite *vaulthttp.FileManagerWriteHandlers
	worktree         *wshttp.WorktreeHandlers
	gitstate         *wshttp.GitstateHandlers
	contextOwnership *wshttp.ContextOwnershipHandlers
	dataCsv          *datahttp.DataCsvHandlers
	workspaceReset   *wshttp.WorkspaceResetHandlers
	recoveryMode     *syshttp.RecoveryModeHandlers
	deployContainer  *deployhttp.DeployContainerHandlers
	think            *agentshttp.ThinkHandlers
	bashAnalyze      *syshttp.BashAnalyzeHandlers
	healthcheck      *syshttp.HealthcheckHandlers
	bootstrap        *syshttp.BootstrapHandlers
	dataYAMLJSON     *datahttp.DataYAMLJSONHandlers
}

// buildDomainHandlers constructs the domain handler set; exits on missing config.
func buildDomainHandlers(deps coreDeps) domainHandlerSet {
	logger, ragSvc, wsRepo, cardReader, workspaceID := deps.logger, deps.ragSvc, deps.wsRepo, deps.cardRepo, deps.workspaceID
	ragSyncer := raginfra.NewRAGSyncerAdapter(ragSvc, logger, wsRepo)

	handoffBasePath := os.Getenv("HANDOFF_BASE_PATH")
	handoffRepo, err := handoffinfra.NewFilesystemRepository(handoffBasePath)
	if err != nil {
		logger.Error("handoff: failed to initialise repository", "err", err)
		os.Exit(1)
	}

	gradleBasePath := os.Getenv("GRADLE_BASE_PATH")
	if gradleBasePath == "" {
		logger.Error("GRADLE_BASE_PATH is required")
		os.Exit(1)
	}

	// CD-FILE-EDIT-SYMBOL-REWRITE: Tier 1 symbol resolution for file.edit-symbol
	// — a free, indexed domain-map lookup (EntityRepo.ListByFile, keyed by the
	// confined absolute path — dm_entities.file is stored as an absolute path,
	// matching what safeFMWFor resolves), tried before the live LSP fallback.
	fmEntityRepo := postgres.NewPgEntityRepo(deps.effectiveIndexPool())
	domainMapLookup := filemanager.DomainMapLookupFn(func(workspaceID, filePath string) ([]filemanager.DomainMapSymbolInfo, error) {
		entities, err := fmEntityRepo.ListByFile(context.Background(), workspaceID, filePath)
		if err != nil {
			return nil, err
		}
		infos := make([]filemanager.DomainMapSymbolInfo, len(entities))
		for i, e := range entities {
			infos[i] = filemanager.DomainMapSymbolInfo{
				Name: e.Name, Kind: string(e.Kind), FQN: e.FQN,
				StartLine: e.Line, EndLine: e.EndLine,
			}
		}
		return infos, nil
	})

	// CD-FILES-SCRATCH-ROOTS: the file read and write tools also reach the OS temp folders.
	scratchRoots, scratchErr := fsconfine.ScratchRoots(os.Getenv(fsconfine.EnvScratchRoots), os.TempDir())
	if scratchErr != nil {
		logger.Error("file tools: invalid scratch roots", "err", scratchErr)
		os.Exit(1)
	}
	logger.Info("file tools: scratch roots", "roots", scratchRoots)
	fileRoots := wsapp.NewGroupRootsResolver(wsRepo).WithScratchRoots(scratchRoots)

	wsRootResolver := postgres.NewWorkspaceRootResolver(wsRepo)
	fmWrite := vaulthttp.NewFileManagerWriteHandlers(wsRootResolver).
		WithGroupRoots(fileRoots).
		WithDomainMapLookup(domainMapLookup).
		WithDoingCardGate(pgDoingCardChecker{pool: deps.pool})
	fmWrite.RAGSyncer = ragSyncer
	fmJYT := vaulthttp.NewFileFormatJYTHandlers().
		WithWorkspaceRoots(wsRootResolver).
		WithGroupRoots(fileRoots).
		WithDoingCardGate(pgDoingCardChecker{pool: deps.pool})
	fmJYT.RAGSyncer = ragSyncer
	fmXP := vaulthttp.NewFileFormatXPHandlers().
		WithWorkspaceRoots(wsRootResolver).
		WithGroupRoots(fileRoots).
		WithDoingCardGate(pgDoingCardChecker{pool: deps.pool})
	fmXP.RAGSyncer = ragSyncer

	handoffHandlers := vaulthttp.NewHandoffHandlers(handoffdom.NewService(handoffRepo), workspaceID)
	handoffHandlers.SetContextEnricher(newCtxEnricherAdapter(
		ctxapp.NewSessionService(deps.ctxSessionRepo, deps.ctxCheckpointRepo),
		ctxapp.NewNoteService(deps.ctxNoteRepo, deps.ctxTodoRepo),
	))
	// CD-RLM-CONTEXT-PATCHES: handoff.query treats Content as a variable to
	// query (chunk + embed + rank) instead of a value copied wholesale into
	// the response — the ephemeral search is per-call, nothing is persisted.
	handoffHandlers.SetQueryService(handoffdom.NewQueryService(
		handoffRepo,
		handoffapp.NewEphemeralChunkSearcher(deps.embedder, chunker.New(512, 50)),
		5,
	))

	// CD-1259: worktree.manage provisions/releases are shadowed into the durable
	// environment registry so manually-provisioned worktrees are discoverable across restart.
	worktreeHandlers := wshttp.NewWorktreeHandlers(wsRepo, cardReader)
	worktreeHandlers.SetRecorder(deps.envRegistry)

	return domainHandlerSet{
		handoff:          handoffHandlers,
		lsp:              raghttp.NewLspHandlers(),
		agentops:         agentshttp.NewAgentopsHandlers(agentopsdom.NewSmalltalkService(agentopsinfra.NewMemoryRepository())),
		pipeline:         obshttp.NewPipelineHandlers(pipelinedom.NewService(pipelineinfra.NewStubRepository())),
		gate:             kbhttp.NewGateHandlers(),
		gradle:           vaulthttp.NewGradleHandlers(gradleBasePath).WithGroupRoots(wsapp.NewGroupRootsResolver(wsRepo)),
		fileFormatJYT:    fmJYT,
		fileFormatXP:     fmXP,
		fileManagerRead:  vaulthttp.NewFileManagerReadHandlers(postgres.NewWorkspaceRootResolver(wsRepo)).WithGroupRoots(fileRoots).WithDomainMapLookup(domainMapLookup),
		fileManagerWrite: fmWrite,
		worktree:         worktreeHandlers,
		gitstate:         wshttp.NewGitstateHandlers(wsRepo),
		contextOwnership: wshttp.NewContextOwnershipHandlers(),
		dataCsv:          datahttp.NewDataCsvHandlersWithProvider(datahttp.NewWorkspacePathProvider(wsRepo, os.Getenv("FILE_BASE_PATH"))),
		workspaceReset:   wshttp.NewWorkspaceResetHandlers(wsRepo),
		recoveryMode:     syshttp.NewRecoveryModeHandlers(),
		deployContainer:  deployhttp.NewDeployContainerHandlers(),
		think:            agentshttp.NewThinkHandlers(),
		bashAnalyze:      syshttp.NewBashAnalyzeHandlers(),
		healthcheck: func() *syshttp.HealthcheckHandlers {
			h := syshttp.NewHealthcheckHandlers(os.Getenv("OLLAMA_URL")).
				WithVersion(version).
				WithPGProber(func(ctx context.Context) syshttp.HealthStatus {
					rep := postgres.InspectDBConfig(ctx, deps.pgCfg, true)
					status := "ok"
					if !rep.Reachable || !rep.Valid {
						status = "error"
					} else if len(rep.Issues) > 0 {
						status = "warn"
					}
					detail := "mode=" + string(rep.Mode) + " provider=" + string(rep.Provider) + " tls=" + rep.TLSMode + " pooler=" + string(rep.PoolerMode)
					if rep.Extensions != nil {
						if rep.Extensions.Ready() {
							detail += " ext=ok"
						} else {
							detail += " ext=missing"
						}
					}
					if len(rep.Issues) > 0 {
						detail += " (" + rep.Issues[0] + ")"
					}
					return syshttp.HealthStatus{Status: status, Detail: detail, LatencyMs: rep.LatencyMs}
				}).
				WithAIProviderProber(func(ctx context.Context) syshttp.HealthStatus {
					ph := infselect.ProbeAllActiveProviders(ctx)
					return syshttp.HealthStatus{Status: ph.Status, Detail: ph.Detail, LatencyMs: ph.LatencyMs}
				}).
				WithActiveProviderName(func() string {
					if infselect.UsesLocalOllama() {
						return "ollama"
					}
					name, _, ok := infselect.ActiveProviderName()
					if !ok {
						return ""
					}
					return name
				})
			if descs, err := infraextplugin.LoadDescriptors("config/external-plugins.yaml"); err != nil {
				logger.Warn("external plugin registry load failed", "err", err)
			} else if len(descs) > 0 {
				h.WithPluginProber(infraextplugin.NewCachedProber(infraextplugin.NewExecRunner(exec.LookPath), descs, 60*time.Second))
			}
			return h
		}(),
		bootstrap:        syshttp.NewBootstrapHandlers(deps.pgCfg.DSN),
		dataYAMLJSON:     datahttp.NewDataYAMLJSONHandlersWithProvider(datahttp.NewWorkspacePathProvider(wsRepo, os.Getenv("FILE_BASE_PATH"))),
	}
}
