package main

import (
	"context"
	"net/http"
	"os"
	"strconv"

	ctxapp "github.com/samuraisatoshi/ukar/internal/app/context"
	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	wskbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	oraclemissapp "github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	runbookforgeapp "github.com/samuraisatoshi/ukar/internal/app/runbookforge"
	skillforgeapp "github.com/samuraisatoshi/ukar/internal/app/skillforge"
	stapp "github.com/samuraisatoshi/ukar/internal/app/skilltelemetry"
	tipapp "github.com/samuraisatoshi/ukar/internal/app/tip"
	usermodelapp "github.com/samuraisatoshi/ukar/internal/app/usermodel"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
	sessionqadomain "github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	tipdomain "github.com/samuraisatoshi/ukar/internal/domain/tip"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	oraclehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/oracle"
	raghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/rag"
	runbookforgehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/runbookforge"
	skillforgehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/skillforge"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	wsraginfra "github.com/samuraisatoshi/ukar/internal/infra/rag"
	sessionqainfra "github.com/samuraisatoshi/ukar/internal/infra/sessionqa"
)

func registerWorkspace(deps coreDeps, mux *http.ServeMux) (httpapi.KBVocabPriorsLoader, oracleConsultWorkspaceDeps) {
	pool := deps.pool
	workspaceID := deps.workspaceID

	wsSvc := wsapp.NewWorkspaceService(deps.wsRepo, deps.wsRepo)
	// EP-117: when a component joins an orchestrator (workspace.link), promote its
	// deploy manifests to the orchestrator scope, tagged owner=component.
	promotion := depapp.NewPromotionService(func(scope string) deploy.ManifestRepo {
		return postgres.NewPgDeployManifestRepo(pool, scope)
	})
	wsSvc.SetComponentJoinHook(func(ctx context.Context, orchestrator, component string) error {
		_, err := promotion.Promote(ctx, component, orchestrator, false)
		return err
	})
	wsHandlers := wshttp.NewWorkspaceHandlers(wsSvc, pool)
	wsBashHandlers := wshttp.NewWorkspaceBashHandlers(deps.wsRepo, nil)
	wsBashHandlers.SetKBAdvisory(newKBAdvisoryAdapter(deps.embedder, postgres.NewVectorStore(pool), postgres.NewPgKBRepo(pool, workspaceID)))

	ctxSessionSvc := ctxapp.NewSessionService(deps.ctxSessionRepo, deps.ctxCheckpointRepo)
	if deps.mans != nil {
		ctxSessionSvc.WithOnFinish(deps.mans.onSessionFinish)
	}
	ctxNoteSvc := ctxapp.NewNoteService(deps.ctxNoteRepo, deps.ctxTodoRepo)
	ctxGitSvc := ctxapp.NewGitContextService(deps.ctxSessionRepo, deps.wsRepo)
	wsGitHandlers := wshttp.NewWorkspaceGitHandlers(ctxGitSvc)
	contextTodoHandlers := wshttp.NewContextTodoHandlers(ctxNoteSvc)

	tipRepo := postgres.NewPgTipRepo(pool, workspaceID)
	tipRAGAdapter := wsraginfra.NewWorkspaceTipRAGAdapter(deps.embedder, postgres.NewVectorStore(pool), tipRepo)
	tipSvc := tipapp.NewTipService(tipRepo, tipRAGAdapter)
	memProj := ontoapp.NewMemoryProjector(deps.ontologySvc)
	if memProj != nil {
		tipSvc.SetOnAdd(func(ctx context.Context, t tipdomain.Tip) {
			_ = memProj.ProjectTip(ctx, t.WorkspaceID, t.ID, t.Content)
		})
	}
	tipHandlers := kbhttp.NewTipHandlers(kbhttp.TipDeps{Svc: tipSvc})

	kbRepo := postgres.NewPgKBRepo(pool, workspaceID)
	kbRAGAdapter := wsraginfra.NewWorkspaceKBRAGAdapter(deps.embedder, postgres.NewVectorStore(pool))
	kbSvc := wskbapp.NewKBService(kbRepo, kbRAGAdapter, deps.logger)
	if memProj != nil || deps.mans != nil {
		kbSvc.SetOnAdd(func(ctx context.Context, e kbdomain.KBEntry) {
			if memProj != nil {
				_ = memProj.ProjectKBEntry(ctx, e.WorkspaceID, e.ID, e.Problem, e.Solution, "")
			}
			if deps.mans != nil {
				deps.mans.EnqueueKBEntry(e)
			}
		})
	}
	kbGraphSearch := wskbapp.NewKBSearchService(
		kbRepo, kbRAGAdapter,
		postgres.NewPgSemanticLinkRepo(pool),
		postgres.NewPgActivationLogRepo(pool),
	)
	kbActivator := postgres.NewPgKBActivateRepo(pool, workspaceID)
	kbHandlers := kbhttp.NewKBHandlers(kbhttp.KBDeps{Svc: kbSvc, GraphSearch: kbGraphSearch, Activator: kbActivator})

	failedAttemptRepo := postgres.NewPgFailedAttemptRepo(pool)
	failedAttemptSvc := ctxapp.NewFailedAttemptService(failedAttemptRepo, deps.ctxSessionRepo, deps.ctxCheckpointRepo, deps.ctxNoteRepo).
		WithDomainKnowledge(ontoapp.NewBriefService(deps.ontologySvc))
	var episodicBriefOpt func(*wshttp.ContextHandlers)
	if deps.mans != nil {
		failedAttemptSvc.WithOnRecord(deps.mans.onFailedAttempt).
			WithEpisodicKnowledge(episodicBriefLinesProvider{rt: deps.mans})
		episodicBriefOpt = wshttp.WithEpisodicBrief(func(ctx context.Context, ws, cardID, query string) any {
			b := deps.mans.BuildEpisodicBrief(ctx, ws, cardID, query)
			if !b.Enabled {
				return nil
			}
			return b
		})
	}
	ctxOpts := []func(*wshttp.ContextHandlers){
		wshttp.WithTipLoader(tipSvc),
		wshttp.WithKBLoader(kbSvc),
		wshttp.WithKBPriorsLoader(kbGraphSearch),
		wshttp.WithFailedAttemptService(failedAttemptSvc),
	}
	if episodicBriefOpt != nil {
		ctxOpts = append(ctxOpts, episodicBriefOpt)
	}
	contextHandlers := wshttp.NewContextHandlers(ctxSessionSvc, ctxNoteSvc, ctxOpts...)

	contextRagHandlers := raghttp.NewContextRAGHandlers(deps.ragSvc, workspaceID)
	ragOracleHandlers := raghttp.NewRagOracleHandlers(deps.ragSvc)

	// CD-ORACLE-MISS-TELEMETRY / CT-ORAMISS-1: log oracle-search queries that
	// scored below threshold (or returned nothing) for later gap analysis.
	oracleMissRepo := postgres.NewPgOracleMissRepo(pool)
	missThreshold := 0.0
	if v := os.Getenv("UKAR_ORACLE_MISS_THRESHOLD"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			missThreshold = f
		}
	}
	missRecorder := oraclemissapp.NewMissRecorder(oracleMissRepo, missThreshold)
	ragOracleHandlers.SetMissRecorder(missRecorder)

	gapsReportSvc := oraclemissapp.NewGapsReportService(oracleMissRepo, deps.embedder, 0)
	oracleGapsReportHandlers := oraclehttp.NewOracleGapsReportHandlers(gapsReportSvc)
	ragVaultHandlers := raghttp.NewRagVaultHandlers(deps.ragSvc, deps.wsRepo)
	ragContractHandlers := raghttp.NewRagContractHandlers(deps.ragSvc) // CD-CONTRACT-F1

	ragLifecycleHandlers := raghttp.NewRagLifecycleHandlers(deps.ragSvc)
	toolAdvisorHandlers := httpapi.NewToolAdvisorHandlers(deps.ragSvc)

	// EP-USER-MODEL-PORTABLE: host-neutral, append-only observation store
	// about the user/workspace (preferences, corrections, confirmations,
	// expertise), reconciled via a local LLM instead of hand-rolled rules.
	// Same OLLAMA_URL/claudecli.Available() fallback chain used elsewhere in
	// this file (e.g. KBDistillationService below) — nil is acceptable here
	// too: Observe/List/History/Import never touch the LLM, only Reconcile
	// does, and it simply errors if llm is nil when called.
	userModelLLM := infselect.SelectReasonerOrNil()
	userModelSvc := usermodelapp.NewUserModelService(postgres.NewPgUserModelStore(pool), userModelLLM)
	userModelHandlers := wshttp.NewUserModelHandlers(userModelSvc)

	// EP-SKILL-USAGE-FEEDBACK / CD-SKILLTELEMETRY-MCP-REPORT: MCP-facing
	// reporting surface over the skilltelemetry domain (invocation write +
	// efficacy read). skilltelemetry_record-invocation is called by the
	// ukar-skill-telemetry.js hook (fonte A — see that file) for hosts that
	// support hooks; a host without hook support MUST instead call this
	// tool as the first step of its own command body (fonte B, host-neutral
	// fallback — documented, not implemented by this card).
	skillTelemetrySvc := stapp.NewTelemetryService(postgres.NewPgSkillTelemetryStore(pool), deps.clock)
	skillTelemetryHandlers := wshttp.NewSkillTelemetryHandlers(skillTelemetrySvc)

	// EP-SKILL-AUTOCREATE / CD-SKILLFORGE-PROMOTION-MCP: skill candidate
	// detection (Publish hook) + human-gated promotion tools. The detector is
	// soft-disabled (kbSvc.SetCandidateDetector never called) when no local
	// LLM backend is available — Publish then behaves exactly as before, same
	// non-fatal soft-fail pattern as userModelLLM/qaHandlers above. The list/
	// get/promote/reject tools stay registered regardless, since they only
	// need the Store, never the detector.
	skillforgeStore := postgres.NewPgSkillforgeStore(pool)
	promotionSvc := skillforgeapp.NewPromotionService(skillforgeStore)
	skillforgeHandlers := skillforgehttp.NewSkillforgeHandlers(skillforgehttp.SkillforgeDeps{Svc: promotionSvc})
	skillforgeLLM := infselect.SelectReasonerOrNil()
	if skillforgeLLM != nil {
		candidateDetectionSvc := skillforgeapp.NewCandidateDetectionService(kbRAGAdapter, kbRepo, skillforgeLLM, skillforgeStore, deps.logger)
		candidateDetectionSvc.SetNoteAdder(ctxNoteSvc)
		kbSvc.SetCandidateDetector(candidateDetectionSvc)
	}

	// EP-RUNBOOK-AUTOCAPTURE / CD-RUNBOOKFORGE-AUTOCAPTURE: runbook-side twin of
	// skillforge. The detector records repeated ad-hoc ops from workspace-bash
	// (fire-and-forget off the hot path) and tracks them as runbook candidates;
	// promotion to a live runbook is ALWAYS human-gated (runbookforge_candidate-
	// promote with by_human=true). The embedding/LLM fuzzy-merge stage is a
	// documented follow-up — the detector is wired exact-op-signature only (no
	// embedder/LLM), so it never makes a model call. The list/get/promote/reject
	// tools stay registered regardless, since they only need the stores.
	runbookforgeStore := postgres.NewPgRunbookforgeStore(pool)
	runbookforgeObsStore := postgres.NewPgRunbookforgeObservationStore(pool)
	runbookRegistrar := runbookapp.NewService(postgres.NewPgRunbookStore(pool), postgres.NewPgRunbookStore(pool))
	runbookforgeIndex := newRunbookIndexAdapter(deps.embedder, postgres.NewVectorStore(pool))
	runbookforgePromotionSvc := runbookforgeapp.NewPromotionService(runbookforgeStore, runbookRegistrar)
	runbookforgePromotionSvc.SetIndexer(runbookforgeIndex)
	runbookforgeDiscoverySvc := runbookforgeapp.NewDiscoveryService(runbookforgeIndex)
	runbookforgeHandlers := runbookforgehttp.NewRunbookforgeHandlers(runbookforgePromotionSvc).
		WithBootWorkspaceID(workspaceID).
		WithDiscovery(runbookforgeDiscoverySvc)
	runbookforgeDetector := runbookforgeapp.NewCandidateDetectionService(runbookforgeObsStore, runbookforgeStore, deps.logger)
	runbookforgeDetector.SetNoteAdder(ctxNoteSvc)
	// CD-RUNBOOKFORGE-FUZZY-ENABLE: enable the fuzzy stage with LOCAL models only
	// (zero cloud cost). embeddinggemma embeds op skeletons for the similarity
	// search; granite4.1:3b (canonical same_op judge — workspace_kb 6932ffaf) judges
	// the hits with a small num_ctx to cap resident memory. Both are best-effort:
	// on any error the detector logs and falls back to exact-hash matching, so a
	// missing/overloaded Ollama never breaks capture.
	runbookforgeDetector.SetEmbedder(deps.embedder)
	if triageLLM := infselect.SelectRoleOrNil(domaininference.RoleTriage); triageLLM != nil {
		runbookforgeDetector.SetLLM(triageLLM)
	}
	wsBashHandlers.SetOpObserver(runbookforgeDetector)
	// CD-RUNBOOKFORGE-NATIVE-BASH-CAPTURE: also capture native Claude Code Bash
	// ops (which bypass system_bash) via the runbookforge.observe endpoint, fed by
	// a global PostToolUse hook. The endpoint resolves the execution's cwd to the
	// owning workspace (discarding anything outside a known workspace) and hands
	// the raw command to the SAME detector.
	runbookforgeHandlers.WithObserver(runbookforgeDetector, newRunbookPathResolver(deps.wsRepo))

	// CD-SCRUM-MASTER-ARBITER: qa_ask/qa_answer/qa_decide/qa_list/qa_status were
	// implemented (sessionqa) but never wired into the mux — every escalation
	// through them, including the antagonist-gate's, was silently failing
	// (best-effort try/catch swallowed it). Soft-fail: a repo init error here
	// disables the qa_* tools but must never block the rest of boot.
	var qaHandlers *wshttp.QAHandlers
	if qaRepo, err := sessionqainfra.NewPgRepository(context.Background(), pool); err != nil {
		deps.logger.Error("sessionqa: repository init failed — qa_* tools disabled", "error", err)
	} else {
		qaOnto := newOntologyBridge(deps.ontologySvc, deps.logger)
		var onDecide func(context.Context, string, sessionqadomain.QAItem)
		if qaOnto != nil || memProj != nil || deps.mans != nil {
			onDecide = func(ctx context.Context, ws string, item sessionqadomain.QAItem) {
				if qaOnto != nil {
					qaOnto.OnQADecided(ctx, ws, item)
				}
				if memProj != nil {
					_ = memProj.ProjectSessionQA(ctx, ws, strconv.FormatInt(item.ID, 10), item.Question, item.Decision)
				}
				if deps.mans != nil {
					deps.mans.EnqueueQADecision(ws, item)
				}
			}
		}
		qaHandlers = wshttp.NewQAHandlers(wshttp.QADeps{
			Svc:             sessionqadomain.NewUseCases(qaRepo),
			BootWorkspaceID: workspaceID,
			OnDecision:      onDecide,
		})
	}

	wsHandlers.Register(mux)
	registerPortability(deps, mux)
	registerMansEndpoints(deps, mux)
	registerMansGovernanceEndpoints(mansGovDeps{
		mans:        deps.mans,
		cards:       deps.cardRepo,
		sessions:    ctxSessionSvc,
		notes:       ctxNoteSvc,
		attempts:    failedAttemptRepo,
		workspaceID: workspaceID,
	}, mux)
	wsBashHandlers.Register(mux)
	wsGitHandlers.Register(mux)
	tipHandlers.Register(mux)
	kbHandlers.Register(mux)
	contextHandlers.Register(mux)
	contextTodoHandlers.Register(mux)
	contextRagHandlers.Register(mux)
	ragOracleHandlers.Register(mux)
	oracleGapsReportHandlers.Register(mux)
	if qaHandlers != nil {
		qaHandlers.Register(mux)
	}
	ragVaultHandlers.Register(mux)
	ragContractHandlers.Register(mux)
	ragLifecycleHandlers.Register(mux)
	toolAdvisorHandlers.Register(mux)
	userModelHandlers.Register(mux)
	skillTelemetryHandlers.Register(mux)
	skillforgeHandlers.Register(mux)
	runbookforgeHandlers.Register(mux)

	// CD-934: kb-oracle-escalate handler
	oracleEscalateHandlers := kbhttp.NewKBOracleEscalateHandlers(kbhttp.KBOracleEscalateDeps{
		KB:         kbRepo,
		Rag:        deps.ragSvc,
		Links:      postgres.NewPgSemanticLinkRepo(pool),
		LinkReader: postgres.NewPgSemanticLinkRepo(pool),
		VaultDir:   os.Getenv("VAULT_BASE_PATH"),
	})
	oracleEscalateHandlers.Register(mux)
	// CT-CONSULT-3: hand back the workspace-scoped collaborators
	// registerOracleConsult reuses (kbSvc/tipSvc/missRecorder) instead of
	// re-instantiating a second KBService/TipService/MissRecorder.
	return kbGraphSearch, oracleConsultWorkspaceDeps{KB: kbSvc, Tip: tipSvc, Miss: missRecorder}
}
