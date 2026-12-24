package icgapp_test

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// testWorkspaceID is the fixed workspace every fakeStore-backed test
// implicitly operates in — these are single-tenant unit tests, not
// multi-workspace isolation tests (see icg_workspace_id_integration_test.go
// in internal/infra/postgres for those).
const testWorkspaceID = "test-ws"

// ─── fake Store ───────────────────────────────────────────────────────────────

type fakeStore struct {
	entities     map[string]icg.Entity
	edges        []icg.Edge
	gate         icg.Gate
	complianceDB []icg.ComplianceRun
	envWorkspace map[string]map[string]bool // workspaceID -> set of envs it claimed
	plans        map[string]icg.ExecutionPlan
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		entities:     map[string]icg.Entity{},
		envWorkspace: map[string]map[string]bool{},
		plans:        map[string]icg.ExecutionPlan{},
	}
}

func (f *fakeStore) addEntity(e icg.Entity) { f.entities[e.ID] = e }
func (f *fakeStore) addEdge(e icg.Edge)     { f.edges = append(f.edges, e) }

func (f *fakeStore) UpsertEntityType(_ context.Context, _ icg.EntityType) error { return nil }
func (f *fakeStore) GetEntityType(_ context.Context, _ string) (icg.EntityType, error) {
	return icg.EntityType{}, icg.ErrTypeNotFound
}
func (f *fakeStore) ListEntityTypes(_ context.Context) ([]icg.EntityType, error)    { return nil, nil }
func (f *fakeStore) UpsertRelationType(_ context.Context, _ icg.RelationType) error { return nil }
func (f *fakeStore) GetRelationType(_ context.Context, _ string) (icg.RelationType, error) {
	return icg.RelationType{}, icg.ErrRelationTypeNotFound
}
func (f *fakeStore) ListRelationTypes(_ context.Context) ([]icg.RelationType, error) {
	return nil, nil
}

func (f *fakeStore) UpsertEntity(_ context.Context, e icg.Entity) error {
	f.entities[e.ID] = e
	return nil
}
func (f *fakeStore) GetEntity(_ context.Context, _, id string) (icg.Entity, error) {
	e, ok := f.entities[id]
	if !ok {
		return icg.Entity{}, icg.ErrEntityNotFound
	}
	return e, nil
}
func (f *fakeStore) GetEntityByName(_ context.Context, _, typeID, env, name string) (icg.Entity, error) {
	for _, e := range f.entities {
		if e.TypeID == typeID && e.Env == env && e.Name == name {
			return e, nil
		}
	}
	return icg.Entity{}, icg.ErrEntityNotFound
}
func (f *fakeStore) ListEntities(_ context.Context, _, env, typeID string, _ icg.ComplianceStatus) ([]icg.Entity, error) {
	var out []icg.Entity
	for _, e := range f.entities {
		if env != "" && e.Env != env {
			continue
		}
		if typeID != "" && e.TypeID != typeID {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
func (f *fakeStore) UpdateEntityCompliance(_ context.Context, _, id string, status icg.ComplianceStatus) error {
	e, ok := f.entities[id]
	if ok {
		e.ComplianceStatus = status
		f.entities[id] = e
	}
	return nil
}
func (f *fakeStore) DeleteEntity(_ context.Context, _, id string) error {
	delete(f.entities, id)
	return nil
}

func (f *fakeStore) UpsertEdge(_ context.Context, e icg.Edge) error {
	f.edges = append(f.edges, e)
	return nil
}
func (f *fakeStore) ListEdgesFrom(_ context.Context, _, entityID string) ([]icg.Edge, error) {
	var out []icg.Edge
	for _, e := range f.edges {
		if e.FromID == entityID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (f *fakeStore) ListEdgesTo(_ context.Context, _, entityID string) ([]icg.Edge, error) {
	var out []icg.Edge
	for _, e := range f.edges {
		if e.ToID == entityID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (f *fakeStore) ListEdgesByEnv(_ context.Context, _, env string) ([]icg.Edge, error) {
	var out []icg.Edge
	for _, e := range f.edges {
		_ = env
		out = append(out, e)
	}
	return out, nil
}

func (f *fakeStore) GetGate(_ context.Context, _, env string) (icg.Gate, error) {
	if f.gate.Env == env {
		return f.gate, nil
	}
	return icg.Gate{Env: env, Status: icg.GateOpen}, nil
}
func (f *fakeStore) UpsertGate(_ context.Context, g icg.Gate) error { f.gate = g; return nil }
func (f *fakeStore) ListGates(_ context.Context, _ string) ([]icg.Gate, error) { return nil, nil }

func (f *fakeStore) GetSessionMarker(_ context.Context, _, _, _ string) (icg.SessionMarker, bool, error) {
	return icg.SessionMarker{}, false, nil
}
func (f *fakeStore) UpsertSessionMarker(_ context.Context, _ icg.SessionMarker) error { return nil }

func (f *fakeStore) InsertComplianceRun(_ context.Context, r icg.ComplianceRun) error {
	f.complianceDB = append(f.complianceDB, r)
	return nil
}
func (f *fakeStore) ListComplianceRuns(_ context.Context, _, _ string, _ int) ([]icg.ComplianceRun, error) {
	return f.complianceDB, nil
}

// Assessment stubs — assessFakeStore in assessment_service_test.go overrides these.
func (f *fakeStore) UpsertAssessment(_ context.Context, _ icg.Assessment) error { return nil }
func (f *fakeStore) GetAssessment(_ context.Context, _, _ string) (icg.Assessment, error) {
	return icg.Assessment{}, icg.ErrAssessmentNotFound
}
func (f *fakeStore) ListActiveAssessments(_ context.Context) ([]icg.Assessment, error) {
	return nil, nil
}

// Template stubs — templateFakeStore in codegen_test.go overrides these.
func (f *fakeStore) UpsertTemplate(_ context.Context, _ icg.Template) error { return nil }
func (f *fakeStore) GetTemplate(_ context.Context, _ string) (icg.Template, error) {
	return icg.Template{}, icg.ErrTemplateNotFound
}
func (f *fakeStore) ListTemplates(_ context.Context) ([]icg.Template, error) { return nil, nil }

func (f *fakeStore) SetEnvWorkspace(_ context.Context, workspaceID, env string) error {
	if f.envWorkspace == nil {
		f.envWorkspace = map[string]map[string]bool{}
	}
	if f.envWorkspace[workspaceID] == nil {
		f.envWorkspace[workspaceID] = map[string]bool{}
	}
	f.envWorkspace[workspaceID][env] = true
	return nil
}
func (f *fakeStore) GetEnvWorkspace(_ context.Context, workspaceID, env string) (bool, error) {
	return f.envWorkspace[workspaceID][env], nil
}

func (f *fakeStore) RunInSnapshotTx(ctx context.Context, fn func(context.Context, icg.Store) error) error {
	return fn(ctx, f)
}

func (f *fakeStore) CreateExecutionPlan(_ context.Context, plan icg.ExecutionPlan) error {
	f.plans[plan.ID] = plan
	return nil
}

func (f *fakeStore) GetExecutionPlan(_ context.Context, _, id string) (icg.ExecutionPlan, error) {
	p, ok := f.plans[id]
	if !ok {
		return icg.ExecutionPlan{}, icg.ErrPlanNotFound
	}
	return p, nil
}

func (f *fakeStore) SaveExecutionPlan(_ context.Context, plan icg.ExecutionPlan, expectedVersion int) error {
	existing, ok := f.plans[plan.ID]
	if !ok {
		return icg.ErrPlanNotFound
	}
	if existing.Version != expectedVersion {
		return icg.ErrPlanVersionConflict
	}
	f.plans[plan.ID] = plan
	return nil
}

func (f *fakeStore) ListActiveExecutionPlans(_ context.Context, _ string) ([]icg.ExecutionPlan, error) {
	var out []icg.ExecutionPlan
	for _, p := range f.plans {
		switch p.Status {
		case icg.PlanValidated, icg.PlanApproved, icg.PlanCompiled:
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeStore) ListExecutionPlanWorkspaces(_ context.Context) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, p := range f.plans {
		if p.WorkspaceID != "" && !seen[p.WorkspaceID] {
			seen[p.WorkspaceID] = true
			out = append(out, p.WorkspaceID)
		}
	}
	return out, nil
}

func (f *fakeStore) ListEnvWorkspaces(_ context.Context) ([]icg.EnvWorkspace, error) {
	var out []icg.EnvWorkspace
	for ws, envs := range f.envWorkspace {
		for env := range envs {
			out = append(out, icg.EnvWorkspace{Env: env, WorkspaceID: ws})
		}
	}
	return out, nil
}

// ─── fake PolicyStore ─────────────────────────────────────────────────────────

type fakePolicyStore struct {
	policies []icg.Policy
}

func (f *fakePolicyStore) AddPolicy(_ context.Context, p icg.Policy) error {
	f.policies = append(f.policies, p)
	return nil
}
func (f *fakePolicyStore) GetPolicy(_ context.Context, id string) (icg.Policy, error) {
	for _, p := range f.policies {
		if p.ID == id {
			return p, nil
		}
	}
	return icg.Policy{}, icg.ErrPolicyNotFound
}
func (f *fakePolicyStore) ListPolicies(_ context.Context, _ icg.PolicyDomain, _ icg.PolicySeverity, activeOnly bool) ([]icg.Policy, error) {
	var out []icg.Policy
	for _, p := range f.policies {
		if activeOnly && !p.Active {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}
func (f *fakePolicyStore) DeactivatePolicy(_ context.Context, id string) error {
	for i, p := range f.policies {
		if p.ID == id {
			f.policies[i].Active = false
			return nil
		}
	}
	return icg.ErrPolicyNotFound
}
