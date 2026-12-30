package main

import (
	"context"
	"fmt"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/app/oracleaudit"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	dminfra "github.com/samuraisatoshi/ukar/internal/infra/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
	oraclehttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/oracle"
	raghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/rag"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/mcptools"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// dataDeps carries the in-memory job managers created by registerData so that
// registerKanban can wire the ReviewFreshnessAdapter (CD-887/CD-889/CD-919).
type dataDeps struct {
	analyzeJobs    *dmapp.AnalyzeJobManager
	ragIndexJobs   *dmapp.RAGIndexJobManager
	timestamps     dmapp.JobTimestampStore
	querySvc       *dmapp.QueryService
	conformanceSvc *dmapp.ConformanceService
	entityRepo     domainmap.EntityReader
	dmOntoAdapter  *dmOntologyAdapter
	toolIntegrity  kbapp.ToolIntegrityPort
}

func registerData(ctx context.Context, deps coreDeps, mux *http.ServeMux) dataDeps {
	// Control plane stays on deps.pool (ontology, workspaces, ICG).
	// Index plane uses deps.effectiveIndexPool() (DomainMap AST, relations, pgvector embeddings).
	pool := deps.pool
	indexPool := deps.effectiveIndexPool()

	// Extractors + domainmap services
	// CD-1157: language→Extractor map lives in newLanguageExtractors(), which has
	// cgo/nocgo variants — CGO builds use tree-sitter extractors; CGO=0 (portable
	// release cross-compile) falls back to the regex extractors for the polyglot
	// languages so ukar-core builds without a C toolchain.
	compositeExt := domainmap.NewCompositeExtractor(newLanguageExtractors())

	unitOfWork := postgres.NewPgUnitOfWork(indexPool)
	vectorStore := postgres.NewVectorStore(indexPool)
	// CD-DOMAINMAP-SECURITY-ROLES: the role step tags entities after persist, into an overlay table.
	secRoleRules, err := dmapp.DefaultSecRoleRules()
	if err != nil {
		panic(fmt.Sprintf("register data: %v", err))
	}
	entityRepo := postgres.NewPgEntityRepo(indexPool)
	relationRepo := postgres.NewPgRelationRepo(indexPool)
	richCtxBridge := newRichEntityContextBridge(indexPool, relationRepo, deps.ontologySvc)
	deltaQueue := dmapp.NewDeltaIndexQueue()
	if deps.ontologySvc != nil {
		deps.ontologySvc.SetOnMutation(func(workspaceID, nodeID string) {
			deltaQueue.Enqueue(dmapp.DeltaEvent{
				WorkspaceID: workspaceID,
				Kind:        dmapp.DeltaChangeOntology,
				Key:         nodeID,
			})
		})
	}
	dmOntoAdapter := newDomainMapOntologyAdapter(deps.ontologySvc, pool, deps.icgStore, entityRepo, deps.logger)
	var ontoSink dmapp.OntologyEnrichmentSink
	if dmOntoAdapter != nil {
		ontoSink = dmOntoAdapter
	}
	analyzeSvc := dmapp.NewAnalyzeService(
		compositeExt, unitOfWork,
		dmapp.Config{
			Clock:        systemClock{},
			RoleTagger:   extractor.NewFileSecRoleTagger(secRoleRules),
			RoleStore:    postgres.NewPgEntityRoleStore(indexPool),
			TagScanner:   extractor.NewFileOntologyTagScanner(),
			OntologySink: ontoSink,
			DeltaQueue:   deltaQueue,
		},
	)

	// EP-118 W2: background fleet worker embeds entities left pending by analyze
	// (EmbeddingID empty), in batch, off the analyze critical path and off active
	// sessions. context.Background — decoupled from any request; one batch at a
	// time keeps the single-slot embed backend from being saturated.
	go dmapp.NewEmbeddingWorker(entityRepo, deps.embedder, vectorStore).
		WithContextProvider(richCtxBridge).
		Run(context.Background())

	snapshotRepo := postgres.NewSnapshotRepo(indexPool, 0)
	domainRootRepo := postgres.NewPgDomainRootRepo(indexPool)
	domainRootSvc := dmapp.NewDomainRootService(domainRootRepo)
	viewRepo := postgres.NewViewRepo(indexPool)
	contractRepo := postgres.NewContractRepo(indexPool)
	conformanceChecker := postgres.NewConformanceChecker(indexPool)

	querySvc := dmapp.NewQueryService(
		entityRepo, entityRepo, relationRepo, relationRepo,
		vectorStore, deps.embedder)
	impactSvc := dmapp.NewImpactService(relationRepo).WithOntologyReader(dmOntoAdapter)
	conformanceSvc := dmapp.NewConformanceService(conformanceChecker).
		WithSemanticChecker(newOntologySprint6Adapter(pool, deps.ontologySvc))
	reportSvc := dmapp.NewReportService(entityRepo, relationRepo, snapshotRepo).WithOntologyReader(dmOntoAdapter)
	dmGhostPurger := postgres.NewPgVectorPurger(indexPool)
	resetSvc := dmapp.NewResetService(entityRepo, relationRepo)
	resetSvc.SetVectorPurger(dmGhostPurger)

	dmHandlers := raghttp.NewDomainMapHandlers(
		analyzeSvc, querySvc, impactSvc, viewRepo,
		entityRepo, deps.wsRepo, deps.analyzeBase, domainRootSvc).
		WithVaultSearcher(deps.ragSvc)
	// CD-WEB-DOMAINMAP-WIZARD: wire the local model as the advisory refiner for
	// domainmap.suggest-roots. Guarded — a deployment without Ollama leaves
	// inference nil and the endpoint reports advisory unavailable (deterministic
	// suggestions still returned), never panics.
	if llm := infselect.SelectCompleterOrNil(); llm != nil {
		dmHandlers.WithInference(llm)
	}
	dmTierBHandlers := raghttp.NewDomainMapTierBHandlers(
		querySvc, impactSvc, conformanceSvc, reportSvc,
		resetSvc, analyzeSvc, contractRepo, viewRepo,
		deps.wsRepo, deps.analyzeBase, domainRootSvc)
	dmTierBHandlers.WithVaultSearcher(deps.ragSvc)

	// CD-DOMAINMAP-VIEW-EXPORT: domainmap.view-export — interactive HTML graph,
	// correlated with kanban docs (epics/cards/cardtasks resolved per-workspace,
	// same factory convention as cardReaderFactory elsewhere) and git history.
	graphExportSvc := dmapp.NewGraphExportService(entityRepo, relationRepo)
	docCorrelationSvc := dmapp.NewDocCorrelationService(
		func(ws string) kanban.EpicRepo { return postgres.NewPgEpicRepo(pool, ws) },
		func(ws string) kanban.CardReader { return postgres.NewPgCardRepo(pool, ws) },
		func(ws string) cardtaskdomain.CardTaskRepository {
			return cardtaskinfra.NewPgCardTaskRepository(pool, ws)
		},
	).WithOntologyCorrelation(dmOntoAdapter)
	gitHistorySvc := dmapp.NewGitHistoryService(nil) // nil → real `git log` via os/exec
	// CD-DOMAINMAP-WORKSPACE-TOPOLOGY: contracts are a single global registry
	// (not workspace-partitioned, CD-CONTRACT-A3) — plain shared instances,
	// no per-workspace factory needed, unlike manifests (governance-scope
	// partitioned, same ManifestFactory convention as register_infra.go).
	workspaceTopologySvc := dmapp.NewWorkspaceTopologyService(
		deps.wsRepo,
		postgres.NewPgContractRepository(pool),
		postgres.NewPgContractDependentRepository(pool),
		func(scope string) deploy.ManifestRepo { return postgres.NewPgDeployManifestRepo(pool, scope) },
	)
	raghttp.NewDomainMapViewExportHandlers(
		graphExportSvc, docCorrelationSvc, gitHistorySvc, workspaceTopologySvc, deps.wsRepo, deps.analyzeBase,
	).Register(mux)

	dmRAGAdapter := dminfra.NewRAGServiceAdapter(deps.ragSvc)
	dmRAGIndexSvc := dmapp.NewRAGIndexService(entityRepo, relationRepo, dmRAGAdapter, systemClock{})
	dmRAGIndexSvc.SetRichContextProvider(richCtxBridge)
	dmRAGIndexSvc.SetOntologyIndexer(dmapp.NewOntologyRAGIndexer(richCtxBridge, dmRAGAdapter))
	go dmapp.NewDeltaRAGWorker(deltaQueue, dmRAGIndexSvc).Run(context.Background())

	// CD-919: PG store persists FinishedAt so ReviewFreshnessGate survives restarts.
	pgJobTimestamps := postgres.NewPgJobTimestampRepo(pool)

	dmRAGIndexJobs := dmapp.NewRAGIndexJobManager(dmRAGIndexSvc, entityRepo, systemClock{}).
		WithTimestampStore(pgJobTimestamps)
	dmRAGIndexHandlers := raghttp.NewDomainMapRAGIndexHandlers(dmRAGIndexJobs).
		WithDeltaStatus(deltaQueue)

	dmAnalyzeJobs := dmapp.NewAnalyzeJobManager(analyzeSvc, systemClock{}).
		WithTimestampStore(pgJobTimestamps).
		WithMaxConcurrent(2) // EP-118 W4: fleet cap — at most 2 analyses at once across workspaces
	dmAnalyzeJobHandlers := raghttp.NewDomainMapAnalyzeJobHandlers(dmAnalyzeJobs, deps.wsRepo, deps.analyzeBase, domainRootSvc)

	// CD-DOMAINMAP-ANALYZE-ALL-ASYNC: analyze-all's own background counterpart
	// — a separate manager/pool from dmAnalyzeJobs (own fleet cap) since a
	// batch here can itself analyze many roots sequentially.
	dmAnalyzeAllJobs := dmapp.NewAnalyzeAllJobManager(analyzeSvc, systemClock{}).
		WithMaxConcurrent(1)
	dmAnalyzeAllJobHandlers := raghttp.NewDomainMapAnalyzeAllJobHandlers(dmAnalyzeAllJobs, deps.wsRepo, deps.analyzeBase, domainRootSvc)

	// CD-DOMAINMAP-ORPHAN-SCOPE-GC / CD-DOMAINMAP-RESET-SCOPED: layer removal (orphan prune and
	// scoped reset) shares one engine, and every removal path purges the ghost vectors it leaves.
	dmScopeStates, dmScopePruner := postgres.NewPgExtractStateRepo(pool), postgres.NewPgOrphanScopePruner(pool)
	dmPruneScopesHandlers := raghttp.NewDomainMapPruneScopesHandlers(dmScopeStates, domainRootSvc, deps.wsRepo, dmScopePruner)
	dmPruneScopesHandlers.SetVectorPurger(dmGhostPurger)
	dmScopedResetHandlers := raghttp.NewDomainMapScopedResetHandlers(dmScopeStates, domainRootSvc, deps.wsRepo, dmScopePruner)
	dmScopedResetHandlers.SetVectorPurger(dmGhostPurger)
	dmTierBHandlers.SetScopedReset(dmScopedResetHandlers)
	dmPurgeVectorsHandlers := raghttp.NewDomainMapPurgeVectorsHandlers(dmGhostPurger, deps.wsRepo)

	// CD-RAGINDEX-ROOT-SCOPED-PRUNE: the index skips what the prune would remove (same plan)
	// and, after a complete run, cleans the stale chunks of the search corpus.
	dmRAGIndexSvc.SetOrphanFileSource(raghttp.NewOrphanFileSource(dmScopeStates, postgres.NewPgScopeStampReader(pool), domainRootSvc, deps.wsRepo, dmScopePruner))
	dmRAGIndexSvc.SetCorpusReconciler(postgres.NewPgCorpusReconciler(pool))

	// CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER: the workspace is a predicate of the corpus search, not a filter afterwards.
	dmRAGSearchAdapter := dminfra.NewRAGSearchAdapter(deps.embedder, postgres.NewPgCorpusSearcher(pool)).
		WithHybridSearcher(hybridDomainMapAdapter{hs: vectorStore})
	dmRAGSearchSvc := dmapp.NewRAGSearchService(dmRAGSearchAdapter)
	dmRAGSearchHandlers := raghttp.NewDomainMapRAGSearchHandlers(dmRAGSearchSvc)

	// CD-1066: oracle.reindex — full rebuild of oracle RAG from disk.
	// Constructed before boot auto-reindex so startup indexing shares the same
	// running guard as POST /tools/oracle.reindex and never overlaps it (#28).
	oracleIndexReader := deps.oracleStore
	oracleReindexSvc := oracleapp.NewReindexService("", oracleIndexReader, deps.ragSvc)
	oracleReindexHandlers := oraclehttp.NewOracleReindexHandlers(oracleReindexSvc)
	oracleReindexHandlers.RunStartup(func() error {
		err := indexOracleGuides(ctx, deps.ragSvc, deps.logger)
		if err != nil {
			deps.logger.Warn("oracle auto-reindex failed", "err", err)
		}
		return err
	})

	rgHandlers := raghttp.NewRAGHandlers(deps.ragSvc)
	rgSnippetHandlers := raghttp.NewRAGSnippetHandlers().WithGroupRoots(wsapp.NewGroupRootsResolver(deps.wsRepo)).WithRefs(deps.refs)
	rgMetadataHandlers := raghttp.NewRAGMetadataHandlers(deps.ragSvc)
	rgTopologyHandlers := raghttp.NewRAGTopologyHandlers(deps.ragSvc)
	rgFileSearchHandlers := raghttp.NewRAGFileSearchHandlers(deps.ragSvc)
	fileQueryInf := infselect.SelectRoleOrNil(domaininference.RoleFileQuery)
	rgFileQueryHandlers := raghttp.NewFileQueryHandlers(deps.ragSvc, "").
		WithModelResolver(func() (string, error) {
			return infselect.ResolveRoleModel(domaininference.RoleFileQuery)
		})
	if fileQueryInf != nil {
		rgFileQueryHandlers.WithCompleter(func(ctx context.Context, prompt string) (string, error) {
			return fileQueryInf.Complete(ctx, domaininference.CompletionRequest{Prompt: prompt})
		})
	}
	rgFileIndexHandlers := raghttp.NewRAGFileIndexHandlers(deps.ragSvc)
	rgPromptHandlers := raghttp.NewPromptHandlers()
	fedKnowledgeSvc := buildFederatedKnowledgeService(pool, deps.ragSvc, deps.ontologySvc, relationRepo)
	knowledgeHandlers := raghttp.NewKnowledgeSearchHandlers(fedKnowledgeSvc)
	contextPackSvc := buildContextPackService(pool, deps.ontologySvc, relationRepo, fedKnowledgeSvc, deps.episodicPackReader())
	contextPackHandlers := raghttp.NewContextPackHandlers(contextPackSvc)

	dmHandlers.Register(mux)
	dmTierBHandlers.Register(mux)
	dmRAGIndexHandlers.Register(mux)
	dmAnalyzeJobHandlers.Register(mux)
	dmAnalyzeAllJobHandlers.Register(mux)
	dmPruneScopesHandlers.Register(mux)
	dmPurgeVectorsHandlers.Register(mux)
	dmRAGSearchHandlers.Register(mux)
	rgHandlers.Register(mux)
	rgSnippetHandlers.Register(mux)
	rgMetadataHandlers.Register(mux)
	rgTopologyHandlers.Register(mux)
	rgFileSearchHandlers.Register(mux)
	rgFileQueryHandlers.Register(mux)
	rgFileIndexHandlers.Register(mux)
	rgPromptHandlers.Register(mux)
	knowledgeHandlers.Register(mux)
	contextPackHandlers.Register(mux)

	// CD-1062: oracle.audit — schema conformance lint for oracle guides.
	oracleAuditHandlers := oraclehttp.NewOracleAuditHandlers("")
	oracleAuditHandlers.Register(mux)

	// CD-1063: oracle.scaffold — domain-specific template engine for new guide files.
	oracleScaffoldHandlers := oraclehttp.NewOracleScaffoldHandlers("")
	oracleScaffoldHandlers.Register(mux)

	// CD-1064: oracle.health — parity check between disk guides and RAG index.
	oracleHealthSvc := oracleapp.NewHealthService("", oracleIndexReader)
	oracleHealthHandlers := oraclehttp.NewOracleHealthHandlers(oracleHealthSvc)
	oracleHealthHandlers.Register(mux)

	oracleReindexHandlers.Register(mux)

	// CD-ORACLE-COVERAGE-AUDIT / CT-ORAAUDIT-1: oracle.coverage-audit — set-diff
	// between MCP tools actually exposed (ukar-mcp/src/tools/*.ts registerTool
	// call sites) and the tools documented in indexed oracle guides.
	oracleCoverageAuditSvc := oracleapp.NewAuditService("")
	oracleGuideToolsLister := postgres.NewOracleGuideRelatedToolsLister(pool)
	oracleCoverageAudit := oracleaudit.NewCoverageAudit(
		mcptools.NewTSToolLister(""),
		oracleGuideToolsLister,
		oraclehttp.NewAuditViolationsAdapter(oracleCoverageAuditSvc),
		oracleGuideToolsLister,
	)
	oracleCoverageAuditHandlers := oraclehttp.NewOracleCoverageAuditHandlers(oracleCoverageAudit)
	oracleCoverageAuditHandlers.Register(mux)

	return dataDeps{
		analyzeJobs:    dmAnalyzeJobs,
		ragIndexJobs:   dmRAGIndexJobs,
		timestamps:     pgJobTimestamps,
		querySvc:       querySvc,
		conformanceSvc: conformanceSvc,
		entityRepo:     entityRepo,
		dmOntoAdapter:  dmOntoAdapter,
		toolIntegrity:  dmRAGSearchAdapter,
	}
}
