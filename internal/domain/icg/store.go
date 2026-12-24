package icg

import "context"

// Store is the domain port for ICG persistence.
// The postgres adapter (PgICGStore) satisfies this interface.
type Store interface {
	// --- Type registry ---
	UpsertEntityType(ctx context.Context, t EntityType) error
	GetEntityType(ctx context.Context, id string) (EntityType, error)
	ListEntityTypes(ctx context.Context) ([]EntityType, error)

	UpsertRelationType(ctx context.Context, t RelationType) error
	GetRelationType(ctx context.Context, id string) (RelationType, error)
	ListRelationTypes(ctx context.Context) ([]RelationType, error)

	// --- Entity instances ---
	// WorkspaceID is mandatory and fail-closed (CD-ICG-WORKSPACE-ID-MANDATORY):
	// entities are keyed by (workspace_id, id), never by id alone, so two
	// workspaces can register the same env:type:name id without colliding.
	UpsertEntity(ctx context.Context, e Entity) error
	GetEntity(ctx context.Context, workspaceID, id string) (Entity, error)
	GetEntityByName(ctx context.Context, workspaceID, typeID, env, name string) (Entity, error)
	ListEntities(ctx context.Context, workspaceID, env, typeID string, status ComplianceStatus) ([]Entity, error)
	UpdateEntityCompliance(ctx context.Context, workspaceID, id string, status ComplianceStatus) error
	DeleteEntity(ctx context.Context, workspaceID, id string) error

	// --- Edges --- (workspace-scoped: an edge only ever links entities of
	// the same workspace, see UpsertEdge's fallback in the postgres adapter)
	UpsertEdge(ctx context.Context, e Edge) error
	ListEdgesFrom(ctx context.Context, workspaceID, entityID string) ([]Edge, error)
	ListEdgesTo(ctx context.Context, workspaceID, entityID string) ([]Edge, error)
	ListEdgesByEnv(ctx context.Context, workspaceID, env string) ([]Edge, error)

	// --- Gates --- (keyed by (workspace_id, env))
	GetGate(ctx context.Context, workspaceID, env string) (Gate, error)
	UpsertGate(ctx context.Context, g Gate) error
	ListGates(ctx context.Context, workspaceID string) ([]Gate, error)

	// --- Session markers --- (keyed by (session_id, workspace_id, env))
	GetSessionMarker(ctx context.Context, workspaceID, sessionID, env string) (SessionMarker, bool, error)
	UpsertSessionMarker(ctx context.Context, m SessionMarker) error

	// --- Compliance runs --- (keyed by (workspace_id, env, id))
	InsertComplianceRun(ctx context.Context, r ComplianceRun) error
	ListComplianceRuns(ctx context.Context, workspaceID, env string, limit int) ([]ComplianceRun, error)

	// --- Assessments --- (keyed by (workspace_id, env))
	UpsertAssessment(ctx context.Context, a Assessment) error
	GetAssessment(ctx context.Context, workspaceID, env string) (Assessment, error)
	ListActiveAssessments(ctx context.Context) ([]Assessment, error)

	// --- Templates --- (global catalog, intentionally NOT workspace-scoped —
	// see CD-ICG-CLOUDRUNJOB-HARDCODED-SA: templates are shared, their
	// content must never bake in a workspace-specific identifier)
	UpsertTemplate(ctx context.Context, t Template) error
	GetTemplate(ctx context.Context, entityType string) (Template, error)
	ListTemplates(ctx context.Context) ([]Template, error)

	// --- Env→Workspace mapping (backup/snapshot destination resolution) ---
	// Keyed by (workspace_id, env) since CD-ICG-WORKSPACE-ID-MANDATORY — two
	// workspaces may legitimately both use an env literally named "dev".
	SetEnvWorkspace(ctx context.Context, workspaceID, env string) error
	// GetEnvWorkspace confirms the (workspaceID, env) pair is linked — it no
	// longer resolves "the" owner of an env, since multiple workspaces can
	// share the same env name.
	GetEnvWorkspace(ctx context.Context, workspaceID, env string) (bool, error)
	// ListEnvWorkspaces returns every (env, workspace) pair — used by the
	// auto-commit decorator (CD-ICG-AUTOCOMMIT-DECORATOR) to know which
	// (workspace, env) pairs to re-export when a global catalog (policy/
	// template/entity type/relation type) mutates, since those have no env
	// of their own.
	ListEnvWorkspaces(ctx context.Context) ([]EnvWorkspace, error)

	// RunInSnapshotTx runs fn against a Store scoped to one consistent,
	// read-only snapshot of the database (REPEATABLE READ on the Postgres
	// adapter) — used by the backup/snapshot Export to read entities, edges,
	// and catalogs without a concurrent write landing mid-read. Implementations
	// without real transactional isolation (in-memory fakes) may simply call
	// fn(ctx, self), since there is no concurrent writer to race against.
	RunInSnapshotTx(ctx context.Context, fn func(ctx context.Context, txStore Store) error) error

	// --- Execution plans (EP-ICG-EXECUTION-PLAN) ---
	CreateExecutionPlan(ctx context.Context, plan ExecutionPlan) error
	GetExecutionPlan(ctx context.Context, workspaceID, id string) (ExecutionPlan, error)
	// SaveExecutionPlan persists plan with optimistic concurrency control:
	// it succeeds only if the stored row's current version equals
	// expectedVersion, atomically bumping to plan.Version. Returns
	// ErrPlanVersionConflict on mismatch, ErrPlanNotFound if the row is gone.
	SaveExecutionPlan(ctx context.Context, plan ExecutionPlan, expectedVersion int) error
	// ListActiveExecutionPlans returns every plan currently in a status
	// subject to staleness invalidation (validated, approved, compiled) — the
	// working set re-checked on every entity/edge/policy mutation. ICG plans
	// are expected to number in the tens to low hundreds per workspace, not
	// thousands, so a full scan per mutation is the right trade-off over an
	// indexed JSONB containment query.
	ListActiveExecutionPlans(ctx context.Context, workspaceID string) ([]ExecutionPlan, error)
	// ListExecutionPlanWorkspaces returns every distinct workspace_id with at
	// least one execution plan — used for policy-change invalidation
	// (CD-ICG-WORKSPACE-ID-MANDATORY). Deliberately independent of
	// ListEnvWorkspaces: a workspace can have plans without ever having
	// called icg.env-workspace-link (that mapping is only for backup/
	// snapshot destination resolution), so driving policy invalidation off
	// it would silently skip those workspaces' plans.
	ListExecutionPlanWorkspaces(ctx context.Context) ([]string, error)
}
