package icghttp

import (
	"context"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ICGSvc is the ICG use-case surface consumed by the HTTP layer.
// Every method taking a workspaceID enforces it fail-closed
// (CD-ICG-WORKSPACE-ID-MANDATORY) — an empty one is rejected by the
// service layer, never silently defaulted.
type ICGSvc interface {
	RegisterEntityType(ctx context.Context, t icg.EntityType) error
	ListEntityTypes(ctx context.Context) ([]icg.EntityType, error)
	RegisterRelationType(ctx context.Context, t icg.RelationType) error
	ListRelationTypes(ctx context.Context) ([]icg.RelationType, error)
	RegisterEntity(ctx context.Context, e icg.Entity) (icg.Entity, error)
	GetEntity(ctx context.Context, workspaceID, id string) (icg.Entity, error)
	UpdateEntity(ctx context.Context, workspaceID, id string, patch icg.Entity) (icg.Entity, error)
	ListEntities(ctx context.Context, workspaceID, env, typeID string, status icg.ComplianceStatus) ([]icg.Entity, error)
	RemoveEntity(ctx context.Context, workspaceID, id, reason string, cascade bool) (icgapp.RemovalResult, error)
	UnlinkEdge(ctx context.Context, workspaceID, edgeID, reason string) (icgapp.EdgeRef, error)
	RetypeEntity(ctx context.Context, workspaceID, id, newType, newID, reason string) (icgapp.RetypeResult, error)
	RefreshEntityLiveStatus(ctx context.Context, workspaceID, entityID string) (icg.Entity, error)
	LinkEdge(ctx context.Context, e icg.Edge) (icg.Edge, error)
	GraphView(ctx context.Context, workspaceID, sessionID, env string) (icg.Graph, error)
	GateCheck(ctx context.Context, workspaceID, sessionID, env string) (icg.GateCheckResult, error)
	GateOverride(ctx context.Context, workspaceID, sessionID, env, reason string) error

	// Policy management (W2-1) — global catalog, not workspace-scoped.
	AddPolicy(ctx context.Context, p icg.Policy) error
	ListPolicies(ctx context.Context, domain icg.PolicyDomain, severity icg.PolicySeverity, activeOnly bool) ([]icg.Policy, error)
	DeactivatePolicy(ctx context.Context, id string) error

	// Compliance evaluation (W2-2/W2-3)
	ComplianceEval(ctx context.Context, workspaceID, sessionID, env, entityID string) (icgapp.EvalReport, error)
	ComplianceReport(ctx context.Context, workspaceID, sessionID, env string) (icgapp.GroupedReport, error)
	GraphDiff(ctx context.Context, workspaceID, envA, envB string) (icgapp.GraphDiffResult, error)

	// Scheduled assessment (W3-1)
	ScheduleAssessment(ctx context.Context, workspaceID, env string, intervalMinutes int, autoDiscover bool) (icg.Assessment, error)
	AssessmentStatus(ctx context.Context, workspaceID, env string) (icg.Assessment, error)

	// Gate listing (W3-3)
	ListGates(ctx context.Context, workspaceID string) ([]icg.Gate, error)

	// Discovery (W0 — EP-112)
	ImportFromState(ctx context.Context, workspaceID, source, path, env string, dryRun bool) (icgapp.ImportResult, error)
	Discover(ctx context.Context, workspaceID, provider, project, env string, kinds []string, dryRun bool) (icgapp.ImportResult, error)

	// Change history (EP-113)
	EntityHistory(ctx context.Context, workspaceID, entityID string, limit int, since time.Time) ([]icg.EntityEvent, error)
	EdgeHistory(ctx context.Context, workspaceID, edgeID string, limit int, since time.Time) ([]icg.EntityEvent, error)

	// Lifecycle wizard engine (EP-112 W7)
	LifecycleNext(ctx context.Context, workspaceID, env, intent string, drift icgapp.DriftFacts) (icg.InfraAction, error)

	// Config value-source derivation (EP-115 W4)
	ResolveConfig(ctx context.Context, workspaceID, env string) (icg.Resolution, error)

	// Env→Workspace mapping (backup/snapshot, CD-ICG-ENV-WORKSPACE-MAP)
	LinkEnvWorkspace(ctx context.Context, env, workspaceID string) error

	// Snapshot export/restore (backup/DR, CD-ICG-SNAPSHOT-EXPORT-RESTORE)
	ExportSnapshot(ctx context.Context, workspaceID, env string) (icg.PublishResult, error)
	RestoreSnapshotFromGit(ctx context.Context, workspaceID, env string, dryRun bool) (icgapp.RestoreResult, error)
}
