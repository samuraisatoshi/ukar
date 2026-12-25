package main

import (
	"context"
	"net/http"
	"os"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	kbkbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	provisionapp "github.com/samuraisatoshi/ukar/internal/app/provision"
	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	sessionqadomain "github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/worktree"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
	"github.com/samuraisatoshi/ukar/internal/infra/envprobe"
	envhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/environment"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	obshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/obs"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	ollamainfra "github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/opencodeserve"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	raginfra "github.com/samuraisatoshi/ukar/internal/infra/rag"
	sessionqainfra "github.com/samuraisatoshi/ukar/internal/infra/sessionqa"
	swarminfra "github.com/samuraisatoshi/ukar/internal/infra/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/swarmopencode"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
	worktreeinfra "github.com/samuraisatoshi/ukar/internal/infra/worktree"
	"github.com/samuraisatoshi/ukar/internal/infra/yamlpolicy"
	"strings"
)

// buildAntagonistService wires the cross-vendor antagonist pool using configured
// local zero-key providers first (Magnitude, Ollama) and claude-cli when present.
func buildAntagonistService() *kbapp.AntagonistService {
	var backends []kbapp.AntagonistBackend
	if strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != "" {
		magModel := strings.TrimSpace(os.Getenv("MAGNITUDE_REASONING_MODEL"))
		if magModel == "" {
			magModel = strings.TrimSpace(os.Getenv("MAGNITUDE_MODEL"))
		}
		backends = append(backends, kbapp.AntagonistBackend{
			Vendor:    kbapp.VendorMagnitude,
			Model:     magModel,
			Inference: magnitude.NewReasoningInference(magnitude.NewClient()),
		})
	}
	if strings.TrimSpace(os.Getenv("OLLAMA_URL")) != "" {
		ollamaModel := strings.TrimSpace(os.Getenv("UKAR_ANTAGONIST_OLLAMA_MODEL"))
		if ollamaModel == "" {
			ollamaModel = strings.TrimSpace(os.Getenv("OLLAMA_REASONING_MODEL"))
		}
		if ollamaModel == "" {
			ollamaModel = strings.TrimSpace(os.Getenv("OLLAMA_SIMPLE_MODEL"))
		}
		if ollamaModel == "" {
			ollamaModel = "gemma4:12b-mlx"
		}
		backends = append(backends, kbapp.AntagonistBackend{
			Vendor:    kbapp.VendorOllama,
			Model:     ollamaModel,
			Inference: ollamainfra.NewLocalInferenceForModelNoThink(ollamainfra.NewClient(), ollamaModel),
		})
	}
	if claudecli.Available() {
		backends = append(backends, kbapp.AntagonistBackend{
			Vendor:    kbapp.VendorAnthropic,
			Model:     kbapp.AntagonistModel,
			Inference: claudecli.AntagonistInference(),
		})
	}
	return kbapp.NewMultiProviderAntagonistService(backends...)
}

func registerKanban(deps coreDeps, dd dataDeps, mux *http.ServeMux) *kbapp.GovernanceService {
	pool := deps.pool
	workspaceID := deps.workspaceID
	clock := deps.clock

	cardTaskRepoFor := func(ws string) cardtaskdomain.CardTaskRepository {
		return cardtaskinfra.NewPgCardTaskRepository(pool, ws)
	}
	cardTaskRepo := cardTaskRepoFor(workspaceID)

	// EP-GROOMING-DETERMINISM: the card policy of a workspace is read from its record on each call, so a change by
	// the owner applies at once. With no workspace repository every workspace is on v1.
	var cardPolicy wsdomain.CardPolicySource
	if deps.wsRepo != nil {
		cardPolicy = wsapp.CardPolicySourceFor(deps.wsRepo)
	}

	repoRoot := os.Getenv("UKAR_SWARM_REPO_PATH")
	if repoRoot == "" {
		repoRoot, _ = os.Getwd()
	}
	formalDriftChecker := buildFormalSpecVerification(mux, repoRoot, deps.ontologySvc)

	ontoBridge := newOntologyBridge(deps.ontologySvc, deps.logger)
	var onEpicOnto func(context.Context, string, kanban.Epic, kbapp.EpicOntologyHints)
	if ontoBridge != nil {
		onEpicOnto = func(ctx context.Context, ws string, e kanban.Epic, hints kbapp.EpicOntologyHints) {
			ontoBridge.EmitEpicOntology(ctx, ws, e.ID, e.Title, e.Description, string(e.Status), hints)
		}
	}

	cardSvcFactory := func(wsID string) kbhttp.CardSvc {
		wsCardRepo := postgres.NewPgCardRepo(pool, wsID)
		wsBoardRepo := postgres.NewPgBoardRepo(pool, wsID)
		return kbapp.NewCardService(kbapp.CardPorts{
			Reader: wsCardRepo, Writer: wsCardRepo, Criteria: wsCardRepo,
			Links: wsCardRepo, Board: wsBoardRepo,
			Gates:    postgres.NewPgGateRepo(pool, wsID),
			Metadata: wsCardRepo,
			Epics:    postgres.NewPgEpicRepo(pool, wsID),
			Sprints:  postgres.NewPgSprintRepo(pool, wsID),
			Lifecycle: kbapp.NewSprintService(
				postgres.NewPgSprintRepo(pool, wsID), wsCardRepo, clock),
			CardTaskChecker: kbinfra.NewHasTasksAdapter(
				cardtaskinfra.NewPgCardTaskRepository(pool, wsID)),
			Ontology: ontoBridge,
			FormalDrift: formalDriftChecker,
		}, clock, wsID).WithCardPolicyV2(wsapp.CardPolicyV2Check(cardPolicy, wsID))
	}
	cardsReaderFactory := func(wsID string) kanban.CardReader {
		return postgres.NewPgCardRepo(pool, wsID)
	}

	cardSvc := kbapp.NewCardService(kbapp.CardPorts{
		Reader: deps.cardRepo, Writer: deps.cardRepo, Criteria: deps.cardRepo,
		Links: deps.cardRepo, Board: deps.boardRepo,
		Gates:             deps.gateRepo,
		Metadata:          deps.cardRepo,
		Epics:             deps.epicRepo,
		Sprints:           deps.sprintRepo,
		Lifecycle:         kbapp.NewSprintService(deps.sprintRepo, deps.cardRepo, clock),
		ScopeDocFreshness: raginfra.NewScopeDocFreshnessAdapter(deps.ragSvc),
		CardTaskChecker:   kbinfra.NewHasTasksAdapter(cardtaskinfra.NewPgCardTaskRepository(pool, workspaceID)),
		ReviewFreshness:   kbinfra.NewReviewFreshnessAdapter(dd.analyzeJobs, dd.ragIndexJobs, workspaceID).WithTimestampStore(dd.timestamps),
		Ontology:          ontoBridge,
		OntologyGate:      newOntologySprint6Adapter(pool, deps.ontologySvc),
		FormalDrift:       formalDriftChecker,
	}, clock, workspaceID).WithCardPolicyV2(wsapp.CardPolicyV2Check(cardPolicy, workspaceID))
	sprintSvc := kbapp.NewSprintService(deps.sprintRepo, deps.cardRepo, clock,
		kbapp.SprintSwapPorts{
			CardReader: deps.cardRepo,
			CardWriter: deps.cardRepo,
			CardMeta:   deps.cardRepo,
		})
	epicSvc := kbapp.NewEpicService(deps.epicRepo, clock).WithOntology(workspaceID, ontoBridge)
	govSvc := kbapp.NewGovernanceService(
		deps.cardRepo, deps.gateRepo, clock,
		yamlpolicy.New(deps.policyDir), deps.sprintRepo, cardTaskRepo).
		WithVaultContext(raginfra.NewVaultRAGAdapter(deps.ragSvc, workspaceID)).
		WithOntologyContext(ontoBridge).
		WithCardPolicyV2(wsapp.CardPolicyV2Check(cardPolicy, workspaceID))
	reassignRepo := postgres.NewPgReassignRepo(pool)
	reassignSvc := kbapp.NewReassignService(reassignRepo)

	// canonicalWS resolves a possibly-mis-cased workspace identity (roster
	// alias, stale UKAR_WORKSPACE_ID env var) to its stored canonical casing
	// (CD-UKAR-WS-ID-NORMALIZATION). Also applied as the global X-Ukar-Workspace
	// header middleware in cmd/ukar-core/main.go; kept here too for the
	// body-level workspace_id field, which that header middleware never
	// touches.
	canonicalWS := func(ctx context.Context, raw string) string {
		if canonical, ok := deps.wsRepo.ResolveCanonicalID(ctx, raw); ok {
			return canonical
		}
		return raw
	}

	// Hoisted above kanbanHandlers because EpicGateFactory (below) is wired
	// directly into its KanbanDeps literal. profileSvcFor/ledgerSvcFor are the
	// SAME factories agentProfileHandlers/artifactLedgerHandlers/
	// agentContextResourceHandlers reuse further down — declared once here.
	profileSvcFor := func(ws string) *acapp.ProfileService {
		return acapp.NewProfileService(
			postgres.NewPgAgentContextProfileRepo(pool, ws), postgres.NewPgCardRepo(pool, ws), clock)
	}
	ledgerSvcFor := func(ws string) *acapp.LedgerService {
		return acapp.NewLedgerService(
			postgres.NewPgArtifactLedgerRepo(pool, ws), postgres.NewPgCardRepo(pool, ws), clock)
	}
	// CD-EPIC-ADVERSARIAL-GATE: epic-level adversarial pre-check for
	// kanban.epic-complete, reusing the SAME pinned-model AntagonistService
	// composition as kanban.antagonist-challenge (claudecli.AntagonistInference,
	// never Ollama) and ledgerSvcFor above.
	epicAntagonist := kbapp.NewAntagonistService(claudecli.AntagonistInference())
	epicGateSvcFor := func(ws string) *kbapp.EpicAdversarialGateService {
		return kbapp.NewEpicAdversarialGateService(
			postgres.NewPgEpicRepo(pool, ws), postgres.NewPgCardRepo(pool, ws), postgres.NewPgSprintRepo(pool, ws),
			ledgerSvcFor(ws), epicAntagonist)
	}

	// CD-SPRINT-ORPHAN-SENTINEL: kb_cards.sprint_id has no FK — a card whose
	// sprint was deleted outside the app stays silently pointing nowhere.
	sprintOrphanSvcFor := func(ws string) *kbapp.SprintOrphanService {
		wsCard := postgres.NewPgCardRepo(pool, ws)
		return kbapp.NewSprintOrphanService(wsCard, wsCard, postgres.NewPgSprintRepo(pool, ws), clock)
	}

	// CD-KB-ORACLE-AUTOESCALATE: proactive surfacing of escalation candidates
	// at kanban.sprint-close. qaAsker is nil (surfacing silently disabled) if
	// the sessionqa migration fails — never blocks sprint-close itself.
	escalationScanFor := func(ws string) *kbkbapp.EscalationCandidateService {
		return kbkbapp.NewEscalationCandidateService(postgres.NewPgKBRepo(pool, ws), postgres.NewPgSemanticLinkRepo(pool))
	}
	var qaAsker kbhttp.QAAsker
	if qaRepo, err := sessionqainfra.NewPgRepository(context.Background(), pool); err == nil {
		qaAsker = sessionqadomain.NewUseCases(qaRepo)
	}

	kanbanHandlers := kbhttp.NewKanbanHandlers(kbhttp.KanbanDeps{
		Card: cardSvc, Sprint: sprintSvc, Epic: epicSvc,
		Gov: govSvc, Board: deps.boardSvc, Reassign: reassignSvc,
		Authorizer: deps.wsAuthSvc, // CD-ORCHOPS-A1: group-aware cross-workspace write gate
		CardCost:   cardCostAdapter{tm: deps.tmUseCases},
		SprintCost: sprintCostAdapter{tm: deps.tmUseCases},
		Cards:      deps.cardRepo, Sprints: deps.sprintRepo,
		Epics: deps.epicRepo, WorkspaceID: workspaceID,
		CanonicalWS:  canonicalWS,
		CardFactory:  cardSvcFactory,
		CardsFactory: cardsReaderFactory,
		EpicFactory: func(ws string) kbhttp.EpicSvc {
			return kbapp.NewEpicService(postgres.NewPgEpicRepo(pool, ws), clock).WithOntology(ws, ontoBridge)
		},
		OnEpicOntology: onEpicOnto,
		OntologyBrief: func(ctx context.Context, ws, cardID, _ string) string {
			bs := ontoapp.NewBriefService(deps.ontologySvc)
			if bs == nil {
				return ""
			}
			b, err := bs.BuildBrief(ctx, ontoapp.BriefInput{WorkspaceID: ws, Target: cardID, MaxTokens: 250})
			if err != nil {
				return ""
			}
			return b.Summary
		},
		SprintFactory: func(ws string) kbhttp.SprintSvc {
			wsCard := postgres.NewPgCardRepo(pool, ws)
			return kbapp.NewSprintService(
				postgres.NewPgSprintRepo(pool, ws), wsCard, clock,
				kbapp.SprintSwapPorts{CardReader: wsCard, CardWriter: wsCard, CardMeta: wsCard})
		},
		BoardFactory: func(ws string) kbhttp.BoardSvc {
			wsCard := postgres.NewPgCardRepo(pool, ws)
			return kbapp.NewBoardService(
				wsCard, wsCard,
				postgres.NewPgBoardRepo(pool, ws),
				postgres.NewPgSprintRepo(pool, ws), ws)
		},
		EpicsFactory: func(ws string) kanban.EpicRepo {
			return postgres.NewPgEpicRepo(pool, ws)
		},
		SprintsFactory: func(ws string) kanban.SprintRepo {
			return postgres.NewPgSprintRepo(pool, ws)
		},
		EpicGateFactory:       epicGateSvcFor,
		EscalationScanFactory: escalationScanFor,
		QAAsker:               qaAsker,
		SprintOrphanFactory:   sprintOrphanSvcFor,

		GovFactory: func(ws string) kbhttp.GovSvc {
			return kbapp.NewGovernanceService(
				postgres.NewPgCardRepo(pool, ws),
				postgres.NewPgGateRepo(pool, ws), clock,
				yamlpolicy.New(deps.policyDir),
				postgres.NewPgSprintRepo(pool, ws),
				cardTaskRepoFor(ws)).
				WithVaultContext(raginfra.NewVaultRAGAdapter(deps.ragSvc, ws)).
				WithOntologyContext(ontoBridge).
				WithCardPolicyV2(wsapp.CardPolicyV2Check(cardPolicy, ws))
		},
		KBAggregator: postgres.NewPgKBSprintAggregator(pool),
		Distiller: func() *kbkbapp.KBDistillationService {
			vaultDir := os.Getenv("VAULT_BASE_PATH")
			if vaultDir == "" {
				return nil
			}
			llm := infselect.SelectReasonerOrNil()
			if llm == nil {
				return nil
			}
			return kbkbapp.NewKBDistillationService(llm, vaultDir, postgres.NewPgKBRepo(pool, workspaceID))
		}(),
		SummaryGen: func() *kbkbapp.KBCommunitySummaryService {
			llm := infselect.SelectReasonerOrNil()
			if llm == nil {
				return nil
			}
			return kbkbapp.NewKBCommunitySummaryService(llm, postgres.NewPgKBRepo(pool, workspaceID), postgres.NewPgSemanticLinkRepo(pool), 3)
		}(),
	})

	cardTaskHandlers := kbhttp.NewCardTaskHandlers(cardTaskRepoFor, workspaceID).
		WithAuthorizer(deps.wsAuthSvc).                                                                                     // CD-ORCHOPS-B3: create into an authorized group component
		WithCanonicalWS(canonicalWS).                                                                                       // CD-UKAR-WS-ID-NORMALIZATION: cardtask.get/list/move/update
		WithSprintGate(cardsReaderFactory, func(ws string) kanban.SprintRepo { return postgres.NewPgSprintRepo(pool, ws) }). // CD-CARDTASK-SPRINT-FREEZE-GAP
		WithOntology(ontoBridge)

	cardTaskDecomposeHandlers := kbhttp.NewCardTaskDecomposeHandlers(cardsReaderFactory, cardTaskRepoFor).
		WithAuthorizer(deps.wsAuthSvc).                                                               // CD-ORCHOPS-B3: decompose into an authorized group component
		WithSprints(func(ws string) kanban.SprintRepo { return postgres.NewPgSprintRepo(pool, ws) }). // CD-KANBAN-CREATION-GATE
		WithCanonicalWS(canonicalWS).                                                                 // CD-UKAR-WS-ID-NORMALIZATION
		WithOntology(ontoBridge)

	cardTaskDispatchHandlers := kbhttp.NewCardTaskDispatchHandlers(cardTaskRepoFor, deps.wsRepo).
		WithAuthorizer(deps.wsAuthSvc) // CD-ORCHOPS-B2: dispatch into an authorized group component

	// CD-KANBAN-NEXT-WORK: the unblocked frontier query, workspace-scoped. The
	// DependencyGate only needs Reader+Sprints (DependenciesDone/
	// SprintDependenciesClosed never touch the other ports), so a minimal
	// CardService is built here rather than reusing cardSvcFactory's
	// kbhttp.CardSvc-typed return (that interface doesn't expose the two
	// gate methods).
	nextWorkHandlers := kbhttp.NewNextWorkHandlers(func(ws string) *ctapp.NextWorkService {
		wsCardRepo := postgres.NewPgCardRepo(pool, ws)
		gate := kbapp.NewCardService(kbapp.CardPorts{
			Reader:  wsCardRepo,
			Sprints: postgres.NewPgSprintRepo(pool, ws),
		}, clock, ws)
		return ctapp.NewNextWorkService(
			cardTaskRepoFor(ws), wsCardRepo, postgres.NewPgBoardRepo(pool, ws), gate, ws)
	}, workspaceID)

	// CD-AGENT-PROFILE-HIERARCHY: epic/card-scoped working-context profiles.
	agentProfileHandlers := kbhttp.NewAgentProfileHandlers(func(ws string) *acapp.ProfileService {
		return acapp.NewProfileService(
			postgres.NewPgAgentContextProfileRepo(pool, ws), postgres.NewPgCardRepo(pool, ws), clock)
	}, workspaceID)

	// CD-CARD-ARTIFACT-LEDGER: explicit record of files produced per card/epic.
	artifactLedgerHandlers := kbhttp.NewArtifactLedgerHandlers(ledgerSvcFor, workspaceID)

	// CD-AGENT-CONTEXT-RESOURCE: backs the ukar-mcp ukar://<workspace_id>/agent-context/...
	// ResourceTemplate, reusing profileSvcFor/ledgerSvcFor above and the same
	// group Authorizer as cardtask.decompose.
	agentContextResourceHandlers := kbhttp.NewAgentContextResourceHandlers(profileSvcFor, ledgerSvcFor, workspaceID).
		WithAuthorizer(deps.wsAuthSvc).
		WithCanonicalWS(canonicalWS). // CD-UKAR-WS-ID-NORMALIZATION
		WithWorkerContract(cardtaskdomain.WorkerContractHeader)

	// CD-RLM-CONTEXT-PATCHES: pre-integrate synthesis (RLM pattern) — condenses
	// N ValidationReports into an IntegrationBrief before the fan-in. Nil llm
	// (Ollama unavailable) is handled fail-open inside SynthesizeService.
	synthesizeFor := func(ws string) *ctapp.SynthesizeService {
		llm := infselect.SelectReasonerOrNil()
		return ctapp.NewSynthesizeService(cardTaskRepoFor(ws), llm)
	}
	cardTaskValidateHandlers := kbhttp.NewCardTaskValidateHandlers(cardsReaderFactory, cardTaskRepoFor).
		WithSynthesis(synthesizeFor)

	// Swarm — shares WorktreeProvisioningService (and its baseDir default,
	// worktree.DefaultBaseDir) with worktree.manage and cardtask.dispatch so
	// swarm.status and worktree.manage listActive see the same worktrees.
	swarmRepoPath := os.Getenv("UKAR_SWARM_REPO_PATH")
	if swarmRepoPath == "" {
		if wd, err := os.Getwd(); err == nil {
			swarmRepoPath = wd
		}
	}
	swarmBaseDir := os.Getenv("WORKTREE_BASE_PATH")
	if strings.TrimSpace(swarmBaseDir) == "" {
		swarmBaseDir = worktree.DefaultBaseDir
	}
	swarmWorktreeSvc := worktree.NewWorktreeProvisioningService(swarmRepoPath, swarmBaseDir, worktreeinfra.NewGitAdapter())
	swarmSelector := provisionapp.NewSelector(provisionapp.NewWorktreeAdapter(swarmWorktreeSvc))
	swarmProvisioner := swarmapp.NewSelectorProvisioner(swarmSelector)
	// CD-1259: shadow swarm/dispatch provisions into the durable environment registry.
	swarmProvisioner.SetRecorder(deps.envRegistry, workspaceID)
	cardTaskDispatchHandlers.SetRecorder(deps.envRegistry)

	// EP-SWARM-OPENCODE-BACKEND: one opencode serve process shared by every
	// worker of a swarm run. The Adapter starts/reuses it on StartWorker and
	// stops it once RunCompletionNotifier fires (all workers of a sealed run
	// terminal) — see CD-OPENCODE-SERVER-SUPERVISOR / CD-SWARM-RUN-AGGREGATE.
	opencodeBinary := os.Getenv("UKAR_OPENCODE_BINARY")
	opencodeSupervisor := opencodeserve.NewSupervisor(opencodeBinary, swarmRepoPath)
	opencodeAdapter := swarmopencode.NewAdapter(
		opencodeSupervisor, postgres.NewPgSwarmRunServerRepo(pool), workspaceID)

	// One finisher for both paths: worker events (the tap) and the run seal. Its
	// notifier is the worker registry, the ONLY path that stops a run server
	// (CD-SWARM-WORKER-SESSION-WIRING); the registry stops through the router.
	swarmCoreURL := "http://" + deps.addr
	swarmSessions := opencodeserve.NewWorkerSessions(opencodeSupervisor, swarmSessionPoll)
	swarmRouter, swarmLocalSem := buildSwarmRuntimeRouter(
		mux, swarmCoreURL, workspaceID, opencodeAdapter, opencodeAdapter, swarmSessions, deps.swarmBaseEmitter,
		deps.mcpCatalog, deps.mcpPolicy)
	swarmRegistry := swarmapp.NewWorkerRegistry(swarmRouter)
	swarmFinisher := swarmapp.NewRunFinisher(deps.swarmProj, swarmRegistry)
	swarmEmitter := &swarmTapEmitter{inner: deps.swarmBaseEmitter, proj: deps.swarmProj, finisher: swarmFinisher}
	wsWorktreeResolver := newWorkspaceWorktreeResolver(deps.wsRepo, swarmBaseDir, func(ws string, p *swarmapp.SelectorProvisioner) {
		p.SetRecorder(deps.envRegistry, ws)
	})
	swarmSvc := swarmapp.NewSwarmService(swarmProvisioner, swarmEmitter).
		WithWorkspaceResolver(wsWorktreeResolver).
		WithBackendSupervisor(swarmRouter).
		WithRuntimeRouter(swarmRouter).
		WithLocalSemaphore(swarmLocalSem).
		WithWorkerSessions(deps.swarmCtx, swarmRouter, swarmRegistry, deps.swarmWorkerTimeout)
	swarmJSONHandlers := kbhttp.NewSwarmJSONHandlers(swarmSvc, deps.swarmProj, deps.token).
		WithRunFinisher(swarmFinisher).
		WithWorkerContract(cardtaskdomain.WorkerContractHeader)
	// ADR-016: route observability and forced teardown through swarmRouter so all
	// runtimes (opencode, acp, cli, remote, native) are visible and cleanly torn down.
	swarmObservabilityHandlers := kbhttp.NewSwarmObservabilityHandlers(opencodeSupervisor, deps.swarmProj, swarmRouter).WithRouter(swarmRouter)

	// CD-1259 (EP-121 W7): environment registry control-plane tools. The runtime probe
	// reconciles durable rows against live git worktrees.
	envRegistryHandlers := envhttp.NewRegistryHandlers(
		deps.envRegistry,
		envprobe.New(swarmBaseDir, swarmRepoPath),

		deps.wsRepo,
		workspaceID,
	)

	// CD-SWARM-TEAMMATE-REAP: tmux/TeamCreate swarm teammate fleets have no
	// listing API of their own (unlike `claude agents --json` for --background
	// sessions), so the durable envregistry row registered at spawn time is the
	// ONLY way to later discover and force-kill an abandoned one — real-world
	// finding: a 17-day-old swarm with ~60 orphaned descendant processes, found
	// only via manual ps/btop inspection.
	swarmTeammateReapSvc := swarmapp.NewTeammateReapService(deps.envRegistry, swarminfra.NewOSTeammateKiller())
	swarmTeammateHandlers := kbhttp.NewSwarmTeammateHandlers(deps.envRegistry, swarmTeammateReapSvc, workspaceID)

	// Roadmap + token metrics
	roadmapSvcFor := func(ws string) kbhttp.RoadmapServices {
		relR := postgres.NewPgReleaseRepo(pool, ws)
		itemR := postgres.NewPgRoadmapItemRepo(pool, ws)
		return kbhttp.RoadmapServices{
			Rel:  apprd.NewReleaseService(relR, itemR).WithOntology(ontoBridge),
			Item: apprd.NewRoadmapItemService(itemR).WithOntology(ontoBridge),
			View: apprd.NewRoadmapViewService(relR, itemR),
			Cost: apprd.NewRoadmapCostService(relR, itemR,
				epicCostAdapter{cards: deps.cardRepo, tm: deps.tmUseCases}),
		}
	}
	roadmapHandlers := kbhttp.NewRoadmapHandlers(roadmapSvcFor, workspaceID)
	tmHandlers := obshttp.NewTokenMetricsHandlers(obshttp.TokenMetricsDeps{
		Svc:       deps.tmUseCases,
		EpicCards: epicCardResolver{q: deps.cardRepo},
	})
	otelLogsHandlers := obshttp.NewOTelLogsHandler(deps.tmUseCases, workspaceID)
	otelMetricsHandlers := obshttp.NewOTelMetricsHandler(deps.tmUseCases, workspaceID)

	// CD-GROOMING-DET-STE-CHECK: grooming-validate reads the vault doc of a card for the STE check under card policy v2.
	// Without a vault repository the doc is not checked, and the log says why.
	var docReader kbapp.DocTextReader
	if vaultRepo, verr := vaultinfra.NewFilesystemVaultRepository(os.Getenv("VAULT_BASE_PATH")); verr != nil {
		deps.logger.Error("grooming-validate: the doc check is off, no vault repository", "err", verr)
	} else {
		docReader = kbinfra.NewVaultDocTextReader(vaultRepo)
	}

	// CD-GROOMING-DET-DELIVERY-DECOMPOSE: under card policy v2 cardtask.decompose makes one task for each delivery of the doc.
	// Resolve each request's workspace vault via WorkspaceRootResolver (never pinning boot VAULT_BASE_PATH).
	wsVaultResolver := postgres.NewWorkspaceRootResolver(deps.wsRepo)
	openVaultDocReader := func(vaultDir string) (kbapp.DocTextReader, error) {
		repo, verr := vaultinfra.NewFilesystemVaultRepository(vaultDir)
		if verr != nil {
			return nil, verr
		}
		return kbinfra.NewVaultDocTextReader(repo), nil
	}
	docReaderFactory := func(ws string) kbapp.DocTextReader {
		return kbinfra.NewWorkspaceDocTextReader(wsVaultResolver, openVaultDocReader, ws, docReader)
	}
	cardTaskDecomposeHandlers.WithDeliveriesFactory(cardPolicy, docReaderFactory)

	kanbanIntelHandlers := kbhttp.NewKanbanIntelHandlers(kbhttp.KanbanIntelDeps{
		WorkspaceID: workspaceID,
		Gates:       deps.gateRepo,
		GatesFactory: func(ws string) kanban.GateRepo {
			return postgres.NewPgGateRepo(pool, ws)
		},
		CardTasks:        cardTaskRepo,
		CardTasksFactory: cardTaskRepoFor,
		CardsFactory: func(ws string) kanban.CardReader {
			return postgres.NewPgCardRepo(pool, ws)
		},
		MetaFactory: func(ws string) kanban.CardMetadataWriter {
			return postgres.NewPgCardRepo(pool, ws)
		},
		SprintsFactory: func(ws string) kanban.SprintRepo {
			return postgres.NewPgSprintRepo(pool, ws)
		},
		VaultRAGPort: raginfra.NewVaultRAGAdapter(deps.ragSvc, workspaceID),
		VaultRAGPortFactory: func(ws string) kbapp.VaultRAGPort {
			return raginfra.NewVaultRAGAdapter(deps.ragSvc, ws)
		},
		CardPolicy:       cardPolicy,
		DocReader:        docReader,
		DocReaderFactory: docReaderFactory,
	})

	// Register
	kanbanHandlers.RegisterRoutes(mux)
	cardTaskHandlers.Register(mux)
	cardTaskDecomposeHandlers.Register(mux)
	cardTaskDispatchHandlers.Register(mux)
	nextWorkHandlers.Register(mux)
	agentProfileHandlers.Register(mux)
	artifactLedgerHandlers.Register(mux)
	agentContextResourceHandlers.Register(mux)
	cardTaskValidateHandlers.Register(mux)
	mux.HandleFunc("GET /swarm/events", kbhttp.SwarmEventsHandler(deps.swarmBaseEmitter))
	mux.HandleFunc("GET /swarm/snapshot", kbhttp.SwarmSnapshotHandler(deps.swarmProj))
	swarmJSONHandlers.Register(mux)
	swarmObservabilityHandlers.Register(mux)
	envRegistryHandlers.Register(mux)
	swarmTeammateHandlers.Register(mux)
	roadmapHandlers.Register(mux)
	tmHandlers.Register(mux)
	otelLogsHandlers.Register(mux)
	otelMetricsHandlers.Register(mux)
	kanbanIntelHandlers.Register(mux)
	kbhttp.NewSideTaskHandler(postgres.NewPgSideTaskRepo(pool)).Register(mux)
	kbhttp.NewDDRHandlers(kbapp.NewDDRService(postgres.NewPgDDRRepo(pool))).Register(mux)
	kbhttp.NewAntagonistHandlersWithService(buildAntagonistService()).Register(mux)
	kbhttp.NewStackVerdictHandlers(kbapp.NewStackVerdictService(postgres.NewPgStackVerdictRepo(pool), nil)).Register(mux)

	// CT-CONSULT-3: expose govSvc (the SAME GovernanceService instance
	// kanbanHandlers/GovFactory use) so main.go can wire it as
	// oracle.consult's CardNextStepper without a second instantiation.
	return govSvc
}
