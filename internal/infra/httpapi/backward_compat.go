package httpapi

// backward_compat.go — type aliases and wrappers so existing httpapi_test files
// can still reference types that were moved to sub-packages in SP-RF8. These
// aliases keep the integration test suite compiling without requiring mass test
// file migrations.

import (
	appthink "github.com/samuraisatoshi/ukar/internal/app/reflexion"
	apppr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
	iachttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/iac"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	obshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/obs"
	raghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/rag"
	vaulthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/vault"
)

// ── Type aliases ─────────────────────────────────────────────────────────────

type CardCostInfo = kbhttp.CardCostInfo
type CardCostSource = kbhttp.CardCostSource
type SprintCostInfo = kbhttp.SprintCostInfo
type SprintCostSource = kbhttp.SprintCostSource
type GitGuardEvaluator = iachttp.GitGuardEvaluator
type IaCHandlers = iachttp.IaCHandlers
type IaCDeps = iachttp.IaCDeps
type IaCConfigSvc = iachttp.IaCConfigSvc
type IaCDomainSvc = iachttp.IaCDomainSvc
type IaCDriftSvc = iachttp.IaCDriftSvc
type IaCApplySvc = iachttp.IaCApplySvc
type IaCVizSvc = iachttp.IaCVizSvc
type DeployManifestSvc = deployhttp.DeployManifestSvc
type DeployPipelineSvc = deployhttp.DeployPipelineSvc
type DeployGateSvc = deployhttp.DeployGateSvc
type DeployReconcileSvc = deployhttp.DeployReconcileSvc
type DeployGenSvc = deployhttp.DeployGenSvc
type DeployVizSvc = deployhttp.DeployVizSvc
type DeployDeps = deployhttp.DeployDeps
type CardSvc = kbhttp.CardSvc
type SprintSvc = kbhttp.SprintSvc
type EpicSvc = kbhttp.EpicSvc
type GovSvc = kbhttp.GovSvc
type BoardSvc = kbhttp.BoardSvc
type KBSvc = kbhttp.KBSvc
type KBDeps = kbhttp.KBDeps
type KanbanDeps = kbhttp.KanbanDeps
type KanbanIntelDeps = kbhttp.KanbanIntelDeps
type RoadmapServices = kbhttp.RoadmapServices
type OTelLogsSvc = obshttp.OTelLogsSvc
type TokenMetricsDeps = obshttp.TokenMetricsDeps
type VaultDeps = vaulthttp.VaultDeps
type RAGIndexJobPort = raghttp.RAGIndexJobPort
type RAGSearchSvc = raghttp.RAGSearchSvc

// ── Kanban ───────────────────────────────────────────────────────────────────

func NewKanbanHandlers(d kbhttp.KanbanDeps) *kbhttp.KanbanHandlers {
	return kbhttp.NewKanbanHandlers(d)
}

func NewCardTaskDecomposeHandlers(cardsFactory func(string) kanban.CardReader, repoFor func(string) cardtask.CardTaskRepository) *kbhttp.CardTaskDecomposeHandlers {
	return kbhttp.NewCardTaskDecomposeHandlers(cardsFactory, repoFor)
}

func NewCardTaskDispatchHandlers(repoFor func(string) cardtask.CardTaskRepository, wsRepo wsdomain.WorkspaceRepository) *kbhttp.CardTaskDispatchHandlers {
	return kbhttp.NewCardTaskDispatchHandlers(repoFor, wsRepo)
}

func NewRoadmapHandlers(svcFor func(ws string) kbhttp.RoadmapServices, bootWS string) *kbhttp.RoadmapHandlers {
	return kbhttp.NewRoadmapHandlers(svcFor, bootWS)
}

func NewGateHandlers() *kbhttp.GateHandlers { return kbhttp.NewGateHandlers() }

func NewKBHandlers(deps kbhttp.KBDeps) *kbhttp.KBHandlers { return kbhttp.NewKBHandlers(deps) }

func NewKanbanIntelHandlers(d kbhttp.KanbanIntelDeps) *kbhttp.KanbanIntelHandlers {
	return kbhttp.NewKanbanIntelHandlers(d)
}

func NewKanbanIntelHandlersWithClassifier(d kbhttp.KanbanIntelDeps, reasoner inference.LocalInference) *kbhttp.KanbanIntelHandlers {
	return kbhttp.NewKanbanIntelHandlersWithClassifier(d, reasoner)
}

// ── IaC ──────────────────────────────────────────────────────────────────────

func NewAzurePRHandlersWithGuard(svc *apppr.PRService, guard iachttp.GitGuardEvaluator) *iachttp.AzurePRHandlers {
	return iachttp.NewAzurePRHandlersWithGuard(svc, guard)
}

func NewIaCHandlers(d iachttp.IaCDeps) *iachttp.IaCHandlers { return iachttp.NewIaCHandlers(d) }

// ── Deploy ───────────────────────────────────────────────────────────────────

func NewDeployHandlers(d deployhttp.DeployDeps) *deployhttp.DeployHandlers {
	return deployhttp.NewDeployHandlers(d)
}

func NewDeployContainerHandlers() *deployhttp.DeployContainerHandlers {
	return deployhttp.NewDeployContainerHandlers()
}

// ── Agents ───────────────────────────────────────────────────────────────────

func NewAgentopsHandlers(svc agentshttp.AgentopsSvc) *agentshttp.AgentopsHandlers {
	return agentshttp.NewAgentopsHandlers(svc)
}

func NewSquadHandlers() *agentshttp.SquadHandlers { return agentshttp.NewSquadHandlers() }

func NewThinkHandlersWithUC(uc *appthink.ThinkUseCases) *agentshttp.ThinkHandlers {
	return agentshttp.NewThinkHandlersWithUC(uc)
}

// ── Vault ────────────────────────────────────────────────────────────────────

func NewVaultHandlers(d vaulthttp.VaultDeps) *vaulthttp.VaultHandlers {
	return vaulthttp.NewVaultHandlers(d)
}

func NewHandoffHandlers(svc vaulthttp.HandoffSvc, workspaceID string) *vaulthttp.HandoffHandlers {
	return vaulthttp.NewHandoffHandlers(svc, workspaceID)
}

func NewGradleHandlers(basePath string) *vaulthttp.GradleHandlers {
	return vaulthttp.NewGradleHandlers(basePath)
}

func NewFileFormatJYTHandlers() *vaulthttp.FileFormatJYTHandlers {
	return vaulthttp.NewFileFormatJYTHandlers()
}

func NewFileFormatXPHandlers() *vaulthttp.FileFormatXPHandlers {
	return vaulthttp.NewFileFormatXPHandlers()
}

func NewFileManagerReadHandlers() *vaulthttp.FileManagerReadHandlers {
	return vaulthttp.NewFileManagerReadHandlers(nil) // nil resolver → static FILE_BASE_PATH
}

func NewFileManagerWriteHandlers() *vaulthttp.FileManagerWriteHandlers {
	return vaulthttp.NewFileManagerWriteHandlers(nil) // nil resolver → static FILE_BASE_PATH
}

func NewVaultNavigationHandlers(svc vaulthttp.VaultNavSvc) *vaulthttp.VaultNavigationHandlers {
	return vaulthttp.NewVaultNavigationHandlers(svc)
}

func NewVaultCompressHandlers(svc vaulthttp.VaultCompressSvc) *vaulthttp.VaultCompressHandlers {
	return vaulthttp.NewVaultCompressHandlers(svc)
}

// ── Obs ──────────────────────────────────────────────────────────────────────

func NewPipelineHandlers(svc obshttp.PipelineSvc) *obshttp.PipelineHandlers {
	return obshttp.NewPipelineHandlers(svc)
}

func NewTokenMetricsHandlers(d obshttp.TokenMetricsDeps) *obshttp.TokenMetricsHandlers {
	return obshttp.NewTokenMetricsHandlers(d)
}

func NewOTelLogsHandler(svc obshttp.OTelLogsSvc, workspaceID string) *obshttp.OTelLogsHandler {
	return obshttp.NewOTelLogsHandler(svc, workspaceID)
}

// ── RAG ──────────────────────────────────────────────────────────────────────

func NewLspHandlers() *raghttp.LspHandlers { return raghttp.NewLspHandlers() }

func NewContextRAGHandlers(svc raghttp.RAGService, workspaceID string) *raghttp.ContextRAGHandlers {
	return raghttp.NewContextRAGHandlers(svc, workspaceID)
}

func NewRAGHandlers(svc raghttp.RAGService) *raghttp.RAGHandlers {
	return raghttp.NewRAGHandlers(svc)
}

func NewRAGMetadataHandlers(svc raghttp.RAGService) *raghttp.RAGMetadataHandlers {
	return raghttp.NewRAGMetadataHandlers(svc)
}

func NewRAGSnippetHandlers() *raghttp.RAGSnippetHandlers { return raghttp.NewRAGSnippetHandlers() }

func NewRAGSnippetHandlersWithTopology(svc raghttp.RAGService) *raghttp.RAGSnippetHandlers {
	return raghttp.NewRAGSnippetHandlersWithTopology(svc)
}

func NewRAGTopologyHandlers(svc raghttp.RAGService) *raghttp.RAGTopologyHandlers {
	return raghttp.NewRAGTopologyHandlers(svc)
}

func NewRagLifecycleHandlers(svc raghttp.RAGService) *raghttp.RagLifecycleHandlers {
	return raghttp.NewRagLifecycleHandlers(svc)
}

func NewRagOracleHandlers(svc raghttp.RAGService) *raghttp.RagOracleHandlers {
	return raghttp.NewRagOracleHandlers(svc)
}

func NewDomainMapRAGIndexHandlers(jobs raghttp.RAGIndexJobPort) *raghttp.DomainMapRAGIndexHandlers {
	return raghttp.NewDomainMapRAGIndexHandlers(jobs)
}

func NewDomainMapRAGSearchHandlers(svc raghttp.RAGSearchSvc) *raghttp.DomainMapRAGSearchHandlers {
	return raghttp.NewDomainMapRAGSearchHandlers(svc)
}
