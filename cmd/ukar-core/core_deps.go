package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	apppty "github.com/samuraisatoshi/ukar/internal/app/pty"
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
	"github.com/samuraisatoshi/ukar/internal/ontology"
	infrabroker "github.com/samuraisatoshi/ukar/internal/infra/broker"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	mcpcatalog "github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	tokenmetricsinfra "github.com/samuraisatoshi/ukar/internal/infra/tokenmetrics"
	"github.com/jackc/pgx/v5/pgxpool"
)

// coreDeps is the composition root: all services shared across register_*.go files.
type coreDeps struct {
	// Server
	addr        string
	token       string
	authOpts    []httpapi.Option // from UKAR_LOOPBACK_BYPASS (CD-SEC-LOOPBACK-PROXY-BYPASS)
	apiKeySvc   *rbacapp.APIKeyService
	mcpCatalog  *mcpcatalog.Catalog
	mcpPolicy   *apppolicy.Service
	workspaceID string
	logger      *slog.Logger
	clock       systemClock

	// Persistence
	pool      *pgxpool.Pool
	indexPool *pgxpool.Pool
	pgCfg     postgres.Config

	// Embeddings / RAG
	embedder domaininference.Embedder
	// ollamaClient is the SAME Client instance embedder wraps when local Ollama is active — exposed
	// on coreDeps so later register_*.go files (e.g. register_guidefactory.go)
	// can build additional LocalInference instances against it instead of
	// opening a second connection/cooldown-state tracker (CD-ORACLE-GUIDE-FACTORY-T04).
	ollamaClient *ollama.Client
	ragSvc       *ragapp.Service
	// oracleStore is the one oracle store ragSvc writes; ref:oracle reads it (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
	oracleStore *postgres.PgOracleStore
	// refs is the one ref registry, built in main after the artifact store opens.
	refs *ref.Registry

	// Shared repos (used by multiple domains)
	wsRepo   *postgres.PgWorkspaceRepo
	cardRepo *postgres.PgCardRepo

	// Kanban repos + boot-time services (needed for WithAuthorizer wiring)
	sprintRepo *postgres.PgSprintRepo
	epicRepo   *postgres.PgEpicRepo
	gateRepo   *postgres.PgGateRepo
	boardRepo  *postgres.PgBoardRepo
	boardSvc   *kbapp.BoardService
	wsAuthSvc  *wsapp.WorkspaceAuthService

	// Token metrics (kanban + roadmap + otel)
	tmUseCases *tokenmetrics.UseCases

	// Broker + swarm (kanban + code-agents + infra)
	brokerEngine     *appbroker.BrokerEngine
	brokerDLQ        *infrabroker.PgDLQRepo
	swarmProj        *swarmapp.SwarmProjection
	swarmBaseEmitter *infrabroker.SwarmBrokerEmitter
	// swarmCtx lives as long as the core; worker watchers stop with it.
	swarmCtx           context.Context
	swarmWorkerTimeout time.Duration

	// Context repos (workspace-context + handoff enrichment)
	ctxSessionRepo    *postgres.PgSessionRepo
	ctxCheckpointRepo *postgres.PgCheckpointRepo
	ctxNoteRepo       *postgres.PgNoteRepo
	ctxTodoRepo       *postgres.PgTodoRepo

	// Async bash (system domain)
	asyncBashSvc *apppty.AsyncBashService

	// Agent services (code domain — built together due to interdependencies)
	agentProfileRepo       *postgres.PgAgentProfileRepo
	agentRegistrySvc       *appregistry.AgentRegistryService
	agentSchedulerSvc      *appregistry.AgentSchedulerService
	agentProcessSupervisor *appregistry.ClaudeAgentProcessSupervisor
	agentTaskSvc           *appregistry.TaskService
	agentCB                *appregistry.CircuitBreakerService
	agentCache             *appregistry.InMemoryRoutingCache
	agentInbox             *postgres.PgAgentInboxRepo
	agentRoster            *appregistry.SessionRoster
	agentConfigPath        string
	brokerDelivery         *appregistry.BrokerDeliveryPort
	identityCredSvc        *appregistry.IdentityCredentialService
	identityGate           *appregistry.IdentityGate

	// Durable environment registry (EP-121 W7 control plane)
	envRegistry *envregistry.Registry

	// Env paths (data + kanban)
	analyzeBase string
	policyDir   string

	// ADO org (code domain — cred + PR tools)
	adoOrg string

	// ICG (Infrastructure Config Graph)
	icgStore       *postgres.PgICGStore
	icgPolicyStore *postgres.PgICGPolicyStore
	icgEventStore  *postgres.PgICGEventsStore
	// icgSvcRef gets the wired ICG service from registerICG (it runs after the deploy registration).
	icgSvcRef *icgServiceHolder

	// Domain Ontology (EP-ONTO-01)
	ontologyRepo *postgres.PgOntologyRepo
	ontologySvc  *ontoapp.Service

	// Optional MANS episodic memory sidecar (UKAR_EPISODIC_MEMORY_PLUGIN=mans).
	mans *mansRuntime
}

func (d coreDeps) effectiveIndexPool() *pgxpool.Pool {
	if d.indexPool != nil {
		return d.indexPool
	}
	return d.pool
}

// buildCoreDeps constructs all shared infrastructure. Calls os.Exit(1) on fatal
// configuration or connectivity errors — mirrors existing fail-fast behaviour.
func buildCoreDeps(ctx context.Context, logger *slog.Logger) coreDeps {
	addr := os.Getenv("UKAR_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6583"
	}
	token := os.Getenv("UKAR_API_TOKEN")
	if token == "" && !httpapi.IsLoopbackAddr(addr) {
		logger.Error("UKAR_API_TOKEN is required for a non-loopback bind", "addr", addr)
		os.Exit(1)
	}
	authOpts, bypassErr := httpapi.LoopbackBypassOptions(os.Getenv(httpapi.LoopbackBypassEnv), token)
	if bypassErr != nil {
		logger.Error("invalid loopback bypass setting", "error", bypassErr)
		os.Exit(1)
	}
	if envWS := strings.TrimSpace(os.Getenv("UKAR_WORKSPACE_ID")); envWS != "" {
		logger.Warn("UKAR_WORKSPACE_ID ignored by ukar-core daemon for multi-tenant isolation; pass X-Ukar-Workspace or workspace_id per request", "ignored_workspace_id", envWS)
	}
	workspaceID := ""

	// --- Postgres ---
	pgCfg := postgres.ConfigFromEnv()
	pool, pgErr := postgres.NewPool(ctx, pgCfg)
	if pgErr != nil {
		logger.Error("postgres: failed to connect", "dsn", maskDSN(pgCfg.DSN))
		os.Exit(1)
	}
	if err := postgres.RunMigrationsWithConfig(pgCfg); err != nil {
		logger.Error("postgres: migrations failed — refusing to start", "err", err.Error())
		os.Exit(1)
	}
	logger.Info("postgres: schema migrations applied (boot)")

	indexPool := pool
	if pgCfg.IsSplitDB() {
		idxCfg := pgCfg.IndexPoolConfig()
		var idxErr error
		indexPool, idxErr = postgres.NewPool(ctx, idxCfg)
		if idxErr != nil {
			logger.Error("postgres: failed to connect index pool (split-db)", "dsn", maskDSN(idxCfg.DSN))
			os.Exit(1)
		}
		if err := postgres.RunMigrationsWithConfig(idxCfg); err != nil {
			logger.Error("postgres: index pool migrations failed — refusing to start", "err", err.Error())
			os.Exit(1)
		}
		logger.Info("postgres: split-db mode active (control=remote, index=separate)")
	}

	domainTBox, tboxErr := ontology.LoadDomainTBox()
	if tboxErr != nil {
		logger.Error("ontology: failed to load embedded domain-tbox.yaml", "err", tboxErr.Error())
		os.Exit(1)
	}
	ontologyRepo := postgres.NewPgOntologyRepo(pool)
	ontologySvc := ontoapp.NewService(ontologyRepo, ontologyRepo, domainTBox)

	// --- AI Embeddings + RAG ---
	ollamaClient := ollama.NewClient()
	embedProvider := "ollama"
	if rr, err := infselect.ResolveRole(domaininference.RoleEmbed); err == nil {
		embedProvider = strings.ToLower(strings.TrimSpace(rr.Provider.Kind))
	}
	if embedProvider == domaininference.ProviderOllama && !ollamaClient.Available(ctx) {
		logger.Warn("ollama: server not reachable — RAG embeddings will be unavailable",
			"url", os.Getenv("OLLAMA_URL"))
	}
	embedder := infselect.SelectEmbedder(ollamaClient)
	chk := chunker.New(512, 0)
	oracleStore := postgres.NewOracleStore(indexPool)
	ragSvc := ragapp.NewService(chk, embedder, postgres.NewVectorStore(indexPool)).
		WithOracleChunker(chunker.NewOracleChunker()).
		WithOracleStore(oracleStore).
		WithContractChunker(chunker.NewContractChunker()).
		WithVaultChunker(chunker.NewVaultChunker(nil))

	// --- Shared repos ---
	wsRepo := postgres.NewPgWorkspaceRepo(pool)
	cardRepo := postgres.NewPgCardRepo(pool, workspaceID)
	apiKeySvc := rbacapp.NewAPIKeyService(postgres.NewPgAPIKeyRepo(pool), nil)
	authOpts = append(authOpts, httpapi.WithAPIKeyValidator(apiKeySvc))

	// --- Kanban repos + workspace auth wiring ---
	sprintRepo := postgres.NewPgSprintRepo(pool, workspaceID)
	epicRepo := postgres.NewPgEpicRepo(pool, workspaceID)
	gateRepo := postgres.NewPgGateRepo(pool, workspaceID)
	boardRepo := postgres.NewPgBoardRepo(pool, workspaceID)
	boardSvc := kbapp.NewBoardService(cardRepo, cardRepo, boardRepo, sprintRepo, workspaceID)
	wsAuthSvc := wsapp.NewWorkspaceAuthService(wsRepo, wsRepo)
	cardRepo.WithAuthorizer(wsAuthSvc)
	boardSvc.WithAuthorizer(wsAuthSvc)

	// --- Token metrics (CD-736) ---
	tmRepo, tmErr := tokenmetricsinfra.NewPgRepository(ctx, pool)
	if tmErr != nil {
		logger.Error("tokenmetrics: failed to initialise repository", "err", tmErr)
		os.Exit(1)
	}
	tmUseCases := tokenmetrics.NewUseCases(tmRepo)

	// --- Broker (EP-061) ---
	brokerEngine := appbroker.NewBrokerEngine(appbroker.Config{}, systemClock{})
	brokerEngine.Start(ctx)
	brokerDLQ := infrabroker.NewPgDLQRepo(pool, nil)
	swarmBaseEmitter := infrabroker.NewSwarmBrokerEmitter(brokerEngine)
	swarmProj := swarmapp.NewSwarmProjection()
	swarmWorkerTimeout, err := parseSwarmWorkerTimeout(os.Getenv)
	if err != nil {
		logger.Error("swarm: bad worker time limit — refusing to start", "err", err.Error())
		os.Exit(1)
	}

	// --- Context repos (workspace + ADO git guard + handoff enrichment) ---
	ctxSessionRepo := postgres.NewPgSessionRepo(pool)
	ctxCheckpointRepo := postgres.NewPgCheckpointRepo(pool)
	ctxNoteRepo := postgres.NewPgNoteRepo(pool)
	ctxTodoRepo := postgres.NewPgTodoRepo(pool)

	// --- Async bash ---
	asyncBashRepo := postgres.NewAsyncBashJobRepo(pool)
	asyncBashSvc := apppty.NewAsyncBashService(asyncBashRepo)
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			asyncBashSvc.PurgeExpired()
		}
	}()

	// --- Agent services (EP-037, EP-061) ---
	agentProfileRepo := postgres.NewPgAgentProfileRepo(pool)
	agentAuditRepo := postgres.NewPgAuditRepo(pool)
	agentRegistrySvc := appregistry.NewAgentRegistryService(agentProfileRepo, agentAuditRepo, systemClock{})
	agentInstanceRepo := postgres.NewPgAgentInstanceRepo(pool)
	agentHandoffRepo := postgres.NewPgHandoffRepo(pool)
	agentTaskRepo := postgres.NewPgTaskRepo(pool)
	agentTaskSvc := appregistry.NewTaskService(agentTaskRepo, agentProfileRepo, systemClock{})
	agentInbox := postgres.NewPgAgentInboxRepo(pool)
	brokerDelivery := appregistry.NewBrokerDeliveryPortWithInbox(brokerEngine, agentInbox)
	agentPresence := postgres.NewPgSessionPresenceRepo(pool)
	agentRoster := appregistry.NewSessionRosterWithStore(0, agentPresence)
	// CD-1131: rehydrate presence from the durable UNLOGGED store so a fresh ukar-core
	// process immediately sees sessions that announced before this restart.
	if err := agentRoster.Hydrate(ctx); err != nil {
		logger.Warn("roster: presence hydrate failed", "err", err)
	}
	agentRoster.StartRefresher(ctx)

	// CD-1272 (EP-123 W1): durable A2A identity credential service — mints and
	// verifies the per-identity secret that authenticates announce/iam and keys
	// the envelope HMAC (W2). Persists only the hash (migration 0111).
	identityCredSvc := appregistry.NewIdentityCredentialService(
		postgres.NewPgIdentitySecretRepo(pool), nil, 0,
	)
	// CD-1273 (EP-123 W2): identity gate — default OFF (UKAR_A2A_ENFORCE unset), so
	// deploying this changes nothing until the deliberate rollout (CD-1276).
	identityGate := appregistry.NewIdentityGate(appregistry.EnforcementFromEnv(), identityCredSvc)

	// CD-1259 (EP-121 W7): durable environment registry — the control plane for
	// provisioned worktree environments. Hydrate from the UNLOGGED
	// agent_environments table so a fresh process sees environments provisioned before
	// the restart, then start the GC reaper.
	envRegistry := envregistry.New(postgres.NewPgAgentEnvironmentsRepo(pool))
	if err := envRegistry.Hydrate(ctx); err != nil {
		logger.Warn("envregistry: hydrate failed", "err", err)
	}
	envRegistry.StartReaper(ctx)

	agentCB := appregistry.NewCircuitBreakerService(systemClock{})
	agentCache := appregistry.NewInMemoryRoutingCache()

	// Domain-agent process supervisor (CD-A2A-PROCESS-SUPERVISOR): spawns
	// `claude --background` sessions. Only Spawn wires a real process into
	// existence — nothing on the live path calls it yet (SpawnForCapability
	// still only writes a placeholder AgentInstance row), so swapping in the
	// real supervisor here is safe today: Terminate/ListManaged are no-ops
	// for any instance this supervisor didn't itself spawn.
	//
	// workDir is deliberately os.Getwd() — NOT UKAR_ANALYZE_BASE. The two look
	// similar but are not the same thing: UKAR_ANALYZE_BASE is domainmap's
	// analyze-prefix root and can be a grandparent directory (dev/run.sh sets
	// it to dirname(dirname(repo)) for multi-repo analysis scoping), which the
	// spawned `claude --background` process would never actually have as its
	// cwd. workDir here must equal cmd.Dir of the spawned process exactly, or
	// ListManaged/IsAlive/Terminate's cwd-based correlation silently breaks.
	agentWorkDir, wdErr := os.Getwd()
	if wdErr != nil {
		agentWorkDir = "."
	}
	agentProcessSupervisor := appregistry.NewClaudeAgentProcessSupervisor("", agentWorkDir)

	agentSchedulerSvc := appregistry.NewAgentSchedulerService(
		agentInstanceRepo, agentHandoffRepo,
		appregistry.NewBrokerSessionPort(brokerEngine),
		agentProcessSupervisor,
		brokerDelivery,
		systemClock{},
	)
	go appregistry.NewHeartbeatService(
		agentInstanceRepo, agentProcessSupervisor, systemClock{},
	).Start(ctx)
	go appregistry.NewHandoffTimeoutService(agentHandoffRepo, systemClock{}).Start(ctx)

	agentConfigPath := os.Getenv("UKAR_AGENTS_PATH")
	if agentConfigPath == "" {
		agentConfigPath = "ukar-agents.yaml"
	}

	// --- Env paths ---
	analyzeBase := os.Getenv("UKAR_ANALYZE_BASE")
	if analyzeBase == "" {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			analyzeBase = wd
		}
	}
	policyDir := os.Getenv("UKAR_GOVERNANCE_DIR")
	if policyDir == "" {
		policyDir = "config/governance"
	}
	adoOrg := os.Getenv("UKAR_ADO_ORG")
	if adoOrg == "" {
		adoOrg = "example-org"
	}

	return coreDeps{
		addr: addr, token: token, authOpts: authOpts, apiKeySvc: apiKeySvc, workspaceID: workspaceID,
		logger: logger, clock: systemClock{},
		pool: pool, indexPool: indexPool, pgCfg: pgCfg,
		embedder: embedder, ragSvc: ragSvc, ollamaClient: ollamaClient, oracleStore: oracleStore,
		wsRepo: wsRepo, cardRepo: cardRepo,
		sprintRepo: sprintRepo, epicRepo: epicRepo,
		gateRepo: gateRepo, boardRepo: boardRepo,
		boardSvc: boardSvc, wsAuthSvc: wsAuthSvc,
		tmUseCases:   tmUseCases,
		brokerEngine: brokerEngine, brokerDLQ: brokerDLQ,
		swarmProj: swarmProj, swarmBaseEmitter: swarmBaseEmitter,
		swarmCtx: ctx, swarmWorkerTimeout: swarmWorkerTimeout,
		ctxSessionRepo: ctxSessionRepo, ctxCheckpointRepo: ctxCheckpointRepo,
		ctxNoteRepo: ctxNoteRepo, ctxTodoRepo: ctxTodoRepo,
		asyncBashSvc:     asyncBashSvc,
		agentProfileRepo: agentProfileRepo,
		agentRegistrySvc: agentRegistrySvc, agentSchedulerSvc: agentSchedulerSvc,
		agentProcessSupervisor: agentProcessSupervisor,
		agentTaskSvc:           agentTaskSvc, agentCB: agentCB, agentCache: agentCache,
		agentInbox: agentInbox, agentRoster: agentRoster,
		agentConfigPath: agentConfigPath, brokerDelivery: brokerDelivery,
		identityCredSvc: identityCredSvc,
		identityGate:    identityGate,
		envRegistry:     envRegistry,
		analyzeBase:     analyzeBase, policyDir: policyDir, adoOrg: adoOrg,
		icgStore:       postgres.NewPgICGStore(pool),
		icgPolicyStore: postgres.NewPgICGPolicyStore(pool),
		icgEventStore:  postgres.NewPgICGEventsStore(pool),
		icgSvcRef:      &icgServiceHolder{},
		ontologyRepo:   ontologyRepo,
		ontologySvc:    ontologySvc,
		mans:           buildMansRuntime(logger).WithStateStore(postgres.NewPgMansSyncStateRepo(pool)),
	}
}
