package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"sync"

	appadopr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	appcred "github.com/samuraisatoshi/ukar/internal/app/azurecred"
	envsetapp "github.com/samuraisatoshi/ukar/internal/app/envset"
	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	adohttp "github.com/samuraisatoshi/ukar/internal/infra/adohttp"
	infracred "github.com/samuraisatoshi/ukar/internal/infra/azurecred"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
	envsethttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/envset"
	iachttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/iac"
	ontohttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/ontology"
	vaulthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/vault"
	workerfactoryhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workerfactory"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	"github.com/samuraisatoshi/ukar/internal/infra/tlcrs"
	"github.com/samuraisatoshi/ukar/internal/infra/webui"
	workerfactoryinfra "github.com/samuraisatoshi/ukar/internal/infra/workerfactory"
	wsinfra "github.com/samuraisatoshi/ukar/internal/infra/workspace"
	"github.com/google/uuid"
)

func registerCode(deps coreDeps, mux *http.ServeMux) {
	pool := deps.pool
	workspaceID := deps.workspaceID
	clock := deps.clock

	// SDD + formal-spec (EP-055)
	vaulthttp.NewSddHandlers().Register(mux)
	s6Adapter := newOntologySprint6Adapter(deps.pool, deps.ontologySvc, deps.wsRepo)
	var ontoBS *ontoapp.DeterministicBootstrapper
	var ontoQP *ontoapp.QuarantinePromotionService
	var ontoEdgeVerifier *ontoapp.EdgeVerificationService
	var ontoMiner *ontoapp.MiningService
	if deps.ontologySvc != nil {
		ontoBS = ontoapp.NewDeterministicBootstrapper(deps.ontologySvc, s6Adapter).WithDomainMapSource(s6Adapter)
		ontoEdgeVerifier = ontoapp.NewEdgeVerificationService(deps.ontologySvc, newPgOntologyEdgeEvidenceAdapter(deps.pool, deps.wsRepo))
		ontoQP = ontoapp.NewQuarantinePromotionService(deps.ontologySvc).WithEdgeVerifier(ontoEdgeVerifier)
		var proposalInf ontoapp.ProposalInference
		if llm := infselect.SelectCompleterOrNil(); llm != nil {
			proposalInf = newOntologyLLMProposalAdapter(llm)
		}
		ontoWorker := ontoapp.NewLLMProposalWorker(deps.ontologySvc, proposalInf)
		ontoMiner = ontoapp.NewMiningService(ontoWorker, &pgUnmappedModuleReader{pool: deps.pool, wsRepo: deps.wsRepo}).
			WithHashStore(postgres.NewPgOntologyMineHashStore(deps.pool))
	}
	ontoBrief := ontoapp.NewBriefService(deps.ontologySvc)
	ontohttp.NewHandlers(deps.ontologySvc).SetSprint6(ontoBS, ontoQP).SetEdgeVerifier(ontoEdgeVerifier).SetMiner(ontoMiner).SetBrief(ontoBrief).Register(mux)
	formalSpecHandlers := vaulthttp.NewFormalSpecHandlers(tlcrs.NewRunner(os.Getenv(tlcrs.EnvBin))).
		WithWorkspaceRootResolver(func(ctx context.Context, wsID string) string {
			return resolveWorkspaceRepoRoot(ctx, deps.wsRepo, wsID, "")
		}) // CD-TLC-RS-NATIVE
	formalSpecHandlers.Register(mux)
	formalSpecHandlers.RegisterTLC(mux) // formal-spec.tlc-run/tlc-status (tlc-rs, async)

	// Agent registry, config, session, card (EP-037)
	bindingRepo := postgres.NewPgA2ABindingRepo(pool)
	apiKeyBinder := agentshttp.NewAPIKeyIdentityBinder().WithStore(bindingRepo)
	if recs, bErr := bindingRepo.LoadAll(context.Background()); bErr != nil {
		slog.Warn("a2a api-key bindings: load failed at startup", "err", bErr)
	} else {
		for _, rec := range recs {
			apiKeyBinder.Hydrate(rec.Scope, rec.WSLower, rec.SubjectLower, rec.KeyID)
		}
	}
	agentshttp.NewAgentRegistryHandlers(deps.agentRegistrySvc).Register(mux)
	agentshttp.NewAgentConfigHandlers(deps.agentConfigPath).Register(mux)
	agentshttp.NewAgentSessionHandlers(
		deps.agentSchedulerSvc, deps.agentRegistrySvc, deps.agentCB,
		deps.agentCache, clock, deps.agentRoster, deps.brokerDelivery, deps.token).
		WithIdentityGate(deps.identityGate). // CD-1273: send gate (off by default)
		WithAPIKeyBinder(apiKeyBinder).      // ADR-017: remote API-key A2A binding
		Register(mux)
	agentshttp.NewAgentCardHandlers(deps.agentProfileRepo, os.Getenv("UKAR_BASE_URL")).Register(mux)
	// CD-1278: wire the roster so the drain additively reads the durable identity
	// inbox for fixed sessions (backlog survives restart) and inbox-status reports
	// pending per identity.
	agentshttp.NewAgentInboxHandlers(deps.agentInbox).WithIdentityResolver(deps.agentRoster).WithIdentityGate(deps.identityGate).WithAPIKeyBinder(apiKeyBinder).Register(mux)
	// CD-1272 (EP-123 W1): credential bootstrap — gated by peercred over the UDS
	// channel (CD-1277). ownerUID = this process's UID is the local trust anchor.
	agentshttp.NewCredentialHandlers(deps.identityCredSvc, os.Getuid()).Register(mux)
	agentshttp.NewAgentOpsExtHandlers(
		deps.agentSchedulerSvc, deps.agentCB, deps.agentCache, clock, deps.agentConfigPath).Register(mux)
	agentshttp.NewAgentSpawnADKHandlers(deps.agentRegistrySvc, deps.agentSchedulerSvc).Register(mux)
	agentshttp.NewAgentInstancesHandlers(deps.agentProcessSupervisor).Register(mux)
	agentshttp.NewSquadHandlers().WithStore(newPgSquadStoreAdapter(postgres.NewPgSquadRepo(pool))).Register(mux)
	wfSecrets := workerfactoryinfra.NewKeyringSecretStore()
	wfProber := workerfactoryinfra.NewProber(wfSecrets)
	wfRouting := postgres.NewPgWorkerFactoryRoutingRepo(pool)
	workerfactoryhttp.NewHandlers(wfProber, wfSecrets, wfRouting).Register(mux)
	agentshttp.NewAgentA2AHandlers(deps.agentTaskSvc, deps.agentSchedulerSvc, deps.brokerDelivery).Register(mux)
	agentshttp.NewAgentReceiveHandlers(deps.brokerDelivery).Register(mux)
	rosterWSResolver := wsinfra.NewFileWorkspaceResolver()
	// EP-120: cache workspace_id -> canonical resident alias so the roster announce
	// hot path avoids a DB read per heartbeat. Empty alias means "use the id itself".
	var aliasMu sync.Mutex
	aliasCache := map[string]string{}
	resolveAlias := func(workspaceID string) string {
		aliasMu.Lock()
		defer aliasMu.Unlock()
		if a, ok := aliasCache[workspaceID]; ok {
			return a
		}
		a, err := deps.wsRepo.AgentAlias(context.Background(), workspaceID)
		if err != nil {
			return ""
		}
		aliasCache[workspaceID] = a
		return a
	}
	agentshttp.NewAgentRosterHandlers(deps.agentRoster, func(cwd string) string {
		// CD-1164: resolve the REGISTERED canonical workspace id (longest directory-prefix
		// match) so roster attribution matches the kanban/canonical id (e.g. ACME-API, not
		// the lowercase folder base from filepath.Base). Fallback to the file resolver when
		// the cwd is not under any registered workspace.
		if w, err := deps.wsRepo.FindByDirectoryPrefix(context.Background(), cwd); err == nil && w != nil {
			return w.ID.String()
		}
		res, rErr := rosterWSResolver.Resolve(cwd)
		if rErr != nil {
			return ""
		}
		return res.WorkspaceID
	}, resolveAlias).
		WithIdentityGate(deps.identityGate). // CD-1273: announce/iam gate (off by default)
		WithAPIKeyBinder(apiKeyBinder).      // ADR-017: remote API-key A2A binding
		Register(mux)

	// Credential store (EP-051)
	credStore, err := infracred.NewStore()
	if err != nil {
		deps.logger.Error("credential store init failed", "error", err)
		os.Exit(1)
	}
	credProviders := map[domain.CredentialType]domain.CredentialProvider{
		domain.CredentialTypePAT:  infracred.NewPATAdapter(deps.adoOrg, credStore),
		domain.CredentialTypeSSH:  infracred.NewSSHAdapter(deps.adoOrg, credStore),
		domain.CredentialTypeMSAL: infracred.NewMSALAdapter(credStore),
	}
	credSvc := appcred.NewCredentialService(credProviders, credStore)
	iachttp.NewAzureCredHandlers(credSvc).Register(mux)
	webui.NewCredentialUIHandlers(credSvc, deps.adoOrg).Register(mux)

	// ADO (EP-042 W2/W3)
	adoClient := adohttp.New(deps.adoOrg, credStore)
	iachttp.NewAzurePRHandlers(
		appadopr.NewPRService(adoClient).WithSecurityGate(buildSecSurfPRGate(deps), adoClient), // CD-SECSURF-FIREBASE-PR-GATE: register_secsurf_gate.go
		wsapp.NewGitGuard(deps.wsRepo, deps.ctxSessionRepo)).Register(mux)
	iachttp.NewAzureCommentHandlers(appadopr.NewCommentService(adoClient)).Register(mux)
	iachttp.NewADOBoardHandlers(adoClient).Register(mux)
	iachttp.NewADOTestPlanHandlers(adoClient).Register(mux)
	iachttp.NewADOPipelineHandlers(adoClient).Register(mux)

	// EnvSet
	envSetSvc := envsetapp.NewService(
		postgres.NewPgEnvConfigRepo(pool),
		postgres.NewPgEnvSnapshotRepo(pool),
		postgres.NewPgEnvMergeResolutionRepo(pool),
		postgres.SHA256Hasher{}, clock,
		func() string { return uuid.New().String() })
	envsethttp.NewEnvSetHandlers(envSetSvc).WithBootWorkspaceID(workspaceID).Register(mux)

	// Web UI (/ui/*)
	rdViewSvc := apprd.NewRoadmapViewService(
		postgres.NewPgReleaseRepo(pool, workspaceID),
		postgres.NewPgRoadmapItemRepo(pool, workspaceID))
	cardReaderFactory := kanban.CardReaderFactory(func(wsID string) kanban.CardReader {
		return postgres.NewPgCardRepo(pool, wsID)
	})
	wsSvc := wsapp.NewWorkspaceService(deps.wsRepo, deps.wsRepo)
	cardTaskRepo := cardtaskinfra.NewPgCardTaskRepository(pool, workspaceID)
	webui.NewUIHandlers(
		pool, os.Getenv("OLLAMA_URL"),
		deps.wsRepo, deps.wsRepo, wsSvc, deps.cardRepo, "config/ukar.yaml", cardReaderFactory,
		webui.UIHandlersConfig{
			EpicRepo:    deps.epicRepo,
			SprintRepo:  deps.sprintRepo,
			RoadmapSvc:  rdViewSvc,
			TaskStore:   cardTaskRepo,
			WorkspaceID: workspaceID,
			CardWriter:  deps.cardRepo,
		},
	).Register(mux)
}
