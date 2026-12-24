package icgapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ─── fixture types ──────────────────────────────────────────────────────────

// FixtureEdge defines a directed edge from a fixture entity.
type FixtureEdge struct {
	ToName       string `json:"to_name"`
	RelationType string `json:"relation_type"`
}

// FixtureEntity is one node in an inline fixture graph.
type FixtureEntity struct {
	TypeID   string          `json:"type_id"`
	Name     string          `json:"name"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
	Edges    []FixtureEdge   `json:"edges,omitempty"`
}

// PolicyFixture is a mini graph used as test input for icg.test-policy.
type PolicyFixture struct {
	Entities []FixtureEntity `json:"entities"`
}

// SavedFixture is a named fixture persisted in config/icg-fixtures/.
type SavedFixture struct {
	Name           string        `json:"name"`
	PolicyTested   string        `json:"policy_tested"`
	ExpectedResult string        `json:"expected_result"` // "pass" | "fail"
	Fixture        PolicyFixture `json:"fixture"`
}

// SavedFixtureMeta is the lightweight listing entry for icg.fixture-list.
type SavedFixtureMeta struct {
	Name           string `json:"name"`
	PolicyTested   string `json:"policy_tested"`
	ExpectedResult string `json:"expected_result"`
}

// ─── result types ─────────────────────────────────────────────────────────

// PolicyTestResult is the output of a single icg.test-policy invocation.
type PolicyTestResult struct {
	PolicyID   string `json:"policy_id"`
	Result     string `json:"result"` // "pass" | "fail"
	Detail     string `json:"detail,omitempty"`
	Violations int    `json:"violations"`
	Warnings   int    `json:"warnings"`
	Pass       int    `json:"pass"`
	Skipped    int    `json:"skipped"`
}

// PolicyTestSummary is the output of the regression runner (fixture_name=*).
type PolicyTestSummary struct {
	Total    int                `json:"total"`
	Passed   int                `json:"passed"`
	Failed   int                `json:"failed"`
	Skipped  int                `json:"skipped"`
	Failures []PolicyTestResult `json:"failures,omitempty"`
}

// ErrUnknownFixtureEntityType is returned when a fixture references an unregistered entity type.
var ErrUnknownFixtureEntityType = errors.New("icg.test-policy: fixture contains unknown entity type")

const fixturesDir = "config/icg-fixtures"

// ─── service methods ────────────────────────────────────────────────────────

// TestPolicy evaluates policy_id against an inline fixture and returns pass/fail.
func (s *Service) TestPolicy(ctx context.Context, policyID string, fixture PolicyFixture) (PolicyTestResult, error) {
	policy, err := s.policyStore.GetPolicy(ctx, policyID)
	if err != nil {
		return PolicyTestResult{}, fmt.Errorf("icg.test-policy: load policy %q: %w", policyID, err)
	}

	// Validate fixture entity types against registered types.
	knownTypes, err := s.store.ListEntityTypes(ctx)
	if err != nil {
		return PolicyTestResult{}, fmt.Errorf("icg.test-policy: list entity types: %w", err)
	}
	knownSet := make(map[string]bool, len(knownTypes))
	for _, t := range knownTypes {
		knownSet[t.ID] = true
	}
	for _, fe := range fixture.Entities {
		if !knownSet[fe.TypeID] {
			return PolicyTestResult{}, fmt.Errorf("%w: %q", ErrUnknownFixtureEntityType, fe.TypeID)
		}
	}

	report, err := runFixtureEval(ctx, policy, fixture)
	if err != nil {
		return PolicyTestResult{}, err
	}

	result := "pass"
	detail := ""
	if report.Violations > 0 {
		result = "fail"
		if len(report.Runs) > 0 {
			for _, r := range report.Runs {
				if r.Status == "fail" && r.Detail != "" {
					detail = r.Detail
					break
				}
			}
		}
	}

	return PolicyTestResult{
		PolicyID:   policyID,
		Result:     result,
		Detail:     detail,
		Violations: report.Violations,
		Warnings:   report.Warnings,
		Pass:       report.Pass,
		Skipped:    report.Skipped,
	}, nil
}

// FixtureSave persists a named fixture to config/icg-fixtures/{name}.json.
func (s *Service) FixtureSave(_ context.Context, name, policyTested, expectedResult string, fixture PolicyFixture) error {
	if err := os.MkdirAll(fixturesDir, 0755); err != nil {
		return fmt.Errorf("icg.fixture-save: create dir: %w", err)
	}
	sf := SavedFixture{
		Name:           name,
		PolicyTested:   policyTested,
		ExpectedResult: expectedResult,
		Fixture:        fixture,
	}
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return fmt.Errorf("icg.fixture-save: marshal: %w", err)
	}
	path := filepath.Join(fixturesDir, name+".json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("icg.fixture-save: write %s: %w", path, err)
	}
	return nil
}

// FixtureList returns metadata for all saved fixtures in config/icg-fixtures/.
func (s *Service) FixtureList(_ context.Context) ([]SavedFixtureMeta, error) {
	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("icg.fixture-list: read dir: %w", err)
	}
	var metas []SavedFixtureMeta
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, rErr := os.ReadFile(filepath.Join(fixturesDir, e.Name()))
		if rErr != nil {
			continue
		}
		var sf SavedFixture
		if jErr := json.Unmarshal(data, &sf); jErr != nil {
			continue
		}
		metas = append(metas, SavedFixtureMeta{
			Name:           sf.Name,
			PolicyTested:   sf.PolicyTested,
			ExpectedResult: sf.ExpectedResult,
		})
	}
	return metas, nil
}

// TestPolicyAll runs all saved fixtures and returns a regression summary.
// Called when fixture_name="*".
func (s *Service) TestPolicyAll(ctx context.Context) (PolicyTestSummary, error) {
	entries, err := os.ReadDir(fixturesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return PolicyTestSummary{}, nil
		}
		return PolicyTestSummary{}, fmt.Errorf("icg.test-policy(all): read fixtures: %w", err)
	}

	var summary PolicyTestSummary
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, rErr := os.ReadFile(filepath.Join(fixturesDir, e.Name()))
		if rErr != nil {
			summary.Skipped++
			continue
		}
		var sf SavedFixture
		if jErr := json.Unmarshal(data, &sf); jErr != nil {
			summary.Skipped++
			continue
		}
		summary.Total++
		res, tErr := s.TestPolicy(ctx, sf.PolicyTested, sf.Fixture)
		if tErr != nil {
			summary.Failed++
			summary.Failures = append(summary.Failures, PolicyTestResult{
				PolicyID: sf.PolicyTested,
				Result:   "fail",
				Detail:   tErr.Error(),
			})
			continue
		}
		if res.Result == "pass" {
			if sf.ExpectedResult == "fail" {
				summary.Failed++
				res.Detail = "fixture expected fail but got pass"
				summary.Failures = append(summary.Failures, res)
			} else {
				summary.Passed++
			}
		} else {
			if sf.ExpectedResult == "pass" {
				summary.Failed++
				summary.Failures = append(summary.Failures, res)
			} else {
				summary.Passed++
			}
		}
	}
	return summary, nil
}

// ─── in-memory evaluation helpers ───────────────────────────────────────────

// runFixtureEval builds an in-memory graph from fixture and runs the evaluator
// with the given policy as the sole active policy.
func runFixtureEval(ctx context.Context, policy icg.Policy, fixture PolicyFixture) (EvalReport, error) {
	const fixEnv = "fixture"

	// Assign auto-generated IDs to entities; build name→id map.
	nameToID := make(map[string]string, len(fixture.Entities))
	entities := make([]icg.Entity, len(fixture.Entities))
	for i, fe := range fixture.Entities {
		id := fmt.Sprintf("fix-ent-%d", i)
		nameToID[fe.Name] = id
		meta := fe.Metadata
		if meta == nil {
			meta = json.RawMessage("{}")
		}
		entities[i] = icg.Entity{
			ID:        id,
			TypeID:    fe.TypeID,
			Env:       fixEnv,
			Name:      fe.Name,
			Metadata:  meta,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
	}

	// Build edges.
	var edges []icg.Edge
	for i, fe := range fixture.Entities {
		fromID := entities[i].ID
		for j, fe2 := range fe.Edges {
			toID, ok := nameToID[fe2.ToName]
			if !ok {
				continue
			}
			edges = append(edges, icg.Edge{
				ID:           fmt.Sprintf("fix-edge-%d-%d", i, j),
				FromID:       fromID,
				ToID:         toID,
				RelationType: fe2.RelationType,
				CreatedAt:    time.Now(),
			})
		}
	}

	mem := &fixtureMemStore{entities: entities, edges: edges}
	ps := &singlePolicyStore{policy: policy}
	ev := NewICGEvaluator(mem, ps)
	return ev.EvaluateEnv(ctx, fixtureWorkspaceID, fixEnv)
}

// fixtureWorkspaceID is the fixed workspace stamped on every fixture entity
// (fixtureMemStore is single-tenant by design — these are inline test
// fixtures, not real multi-workspace data).
const fixtureWorkspaceID = "fixture-ws"

// ─── fixtureMemStore — minimal icg.Store over in-memory entities/edges ──────

type fixtureMemStore struct {
	entities []icg.Entity
	edges    []icg.Edge
}

func (m *fixtureMemStore) ListEntities(_ context.Context, _, env, typeID string, _ icg.ComplianceStatus) ([]icg.Entity, error) {
	var out []icg.Entity
	for _, e := range m.entities {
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

func (m *fixtureMemStore) ListEdgesByEnv(_ context.Context, _, _ string) ([]icg.Edge, error) {
	return m.edges, nil
}

func (m *fixtureMemStore) GetEntity(_ context.Context, _, id string) (icg.Entity, error) {
	for _, e := range m.entities {
		if e.ID == id {
			return e, nil
		}
	}
	return icg.Entity{}, icg.ErrEntityNotFound
}

// No-op or stub methods to satisfy icg.Store interface.
func (m *fixtureMemStore) UpsertEntityType(_ context.Context, _ icg.EntityType) error { return nil }
func (m *fixtureMemStore) GetEntityType(_ context.Context, _ string) (icg.EntityType, error) {
	return icg.EntityType{}, nil
}
func (m *fixtureMemStore) ListEntityTypes(_ context.Context) ([]icg.EntityType, error) {
	return nil, nil
}
func (m *fixtureMemStore) UpsertRelationType(_ context.Context, _ icg.RelationType) error { return nil }
func (m *fixtureMemStore) GetRelationType(_ context.Context, _ string) (icg.RelationType, error) {
	return icg.RelationType{}, nil
}
func (m *fixtureMemStore) ListRelationTypes(_ context.Context) ([]icg.RelationType, error) {
	return nil, nil
}
func (m *fixtureMemStore) UpsertEntity(_ context.Context, _ icg.Entity) error { return nil }
func (m *fixtureMemStore) GetEntityByName(_ context.Context, _, _, _, _ string) (icg.Entity, error) {
	return icg.Entity{}, icg.ErrEntityNotFound
}
func (m *fixtureMemStore) UpdateEntityCompliance(_ context.Context, _, _ string, _ icg.ComplianceStatus) error {
	return nil
}
func (m *fixtureMemStore) DeleteEntity(_ context.Context, _, _ string) error {
	return nil
}
func (m *fixtureMemStore) UpsertEdge(_ context.Context, _ icg.Edge) error { return nil }
func (m *fixtureMemStore) ListEdgesFrom(_ context.Context, _, fromID string) ([]icg.Edge, error) {
	var out []icg.Edge
	for _, e := range m.edges {
		if e.FromID == fromID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (m *fixtureMemStore) ListEdgesTo(_ context.Context, _, toID string) ([]icg.Edge, error) {
	var out []icg.Edge
	for _, e := range m.edges {
		if e.ToID == toID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (m *fixtureMemStore) GetGate(_ context.Context, workspaceID, env string) (icg.Gate, error) {
	return icg.Gate{WorkspaceID: workspaceID, Env: env, Status: icg.GateOpen}, nil
}
func (m *fixtureMemStore) UpsertGate(_ context.Context, _ icg.Gate) error                 { return nil }
func (m *fixtureMemStore) ListGates(_ context.Context, _ string) ([]icg.Gate, error)      { return nil, nil }
func (m *fixtureMemStore) GetSessionMarker(_ context.Context, _, _, _ string) (icg.SessionMarker, bool, error) {
	return icg.SessionMarker{}, false, nil
}
func (m *fixtureMemStore) UpsertSessionMarker(_ context.Context, _ icg.SessionMarker) error {
	return nil
}
func (m *fixtureMemStore) InsertComplianceRun(_ context.Context, _ icg.ComplianceRun) error {
	return nil
}
func (m *fixtureMemStore) ListComplianceRuns(_ context.Context, _, _ string, _ int) ([]icg.ComplianceRun, error) {
	return nil, nil
}
func (m *fixtureMemStore) UpsertAssessment(_ context.Context, _ icg.Assessment) error { return nil }
func (m *fixtureMemStore) GetAssessment(_ context.Context, _, _ string) (icg.Assessment, error) {
	return icg.Assessment{}, nil
}
func (m *fixtureMemStore) ListActiveAssessments(_ context.Context) ([]icg.Assessment, error) {
	return nil, nil
}
func (m *fixtureMemStore) UpsertTemplate(_ context.Context, _ icg.Template) error { return nil }
func (m *fixtureMemStore) GetTemplate(_ context.Context, _ string) (icg.Template, error) {
	return icg.Template{}, nil
}
func (m *fixtureMemStore) ListTemplates(_ context.Context) ([]icg.Template, error) { return nil, nil }

func (m *fixtureMemStore) SetEnvWorkspace(_ context.Context, _, _ string) error { return nil }
func (m *fixtureMemStore) GetEnvWorkspace(_ context.Context, _, _ string) (bool, error) {
	return false, nil
}

func (m *fixtureMemStore) RunInSnapshotTx(ctx context.Context, fn func(context.Context, icg.Store) error) error {
	return fn(ctx, m)
}

func (m *fixtureMemStore) ListEnvWorkspaces(_ context.Context) ([]icg.EnvWorkspace, error) {
	return nil, nil
}

func (m *fixtureMemStore) CreateExecutionPlan(_ context.Context, _ icg.ExecutionPlan) error {
	return nil
}
func (m *fixtureMemStore) GetExecutionPlan(_ context.Context, _, _ string) (icg.ExecutionPlan, error) {
	return icg.ExecutionPlan{}, icg.ErrPlanNotFound
}
func (m *fixtureMemStore) SaveExecutionPlan(_ context.Context, _ icg.ExecutionPlan, _ int) error {
	return nil
}
func (m *fixtureMemStore) ListActiveExecutionPlans(_ context.Context, _ string) ([]icg.ExecutionPlan, error) {
	return nil, nil
}
func (m *fixtureMemStore) ListExecutionPlanWorkspaces(_ context.Context) ([]string, error) {
	return nil, nil
}

// ─── singlePolicyStore — returns exactly one policy ─────────────────────────

type singlePolicyStore struct {
	policy icg.Policy
}

func (p *singlePolicyStore) AddPolicy(_ context.Context, _ icg.Policy) error { return nil }
func (p *singlePolicyStore) GetPolicy(_ context.Context, id string) (icg.Policy, error) {
	if p.policy.ID == id {
		return p.policy, nil
	}
	return icg.Policy{}, icg.ErrPolicyNotFound
}
func (p *singlePolicyStore) ListPolicies(_ context.Context, _ icg.PolicyDomain, _ icg.PolicySeverity, _ bool) ([]icg.Policy, error) {
	return []icg.Policy{p.policy}, nil
}
func (p *singlePolicyStore) DeactivatePolicy(_ context.Context, _ string) error { return nil }
