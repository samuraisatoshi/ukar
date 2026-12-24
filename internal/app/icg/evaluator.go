package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// RuleResult is the outcome of evaluating one policy against one entity (or env).
// NotEvaluated marks a skip because the env holds nothing the policy applies to.
type RuleResult struct {
	EntityID     string
	PolicyID     string
	Severity     icg.PolicySeverity
	Pass         bool
	Skipped      bool
	NotEvaluated bool
	Detail       string
}

// ruleSpec is the parsed JSONB rule payload from icg_policies.rule.
type ruleSpec struct {
	// Dispatch key: absent → entity/metadata eval; "must_have_relation" → relation eval; "schema_parity" → parity eval
	Check string `json:"check"`

	// Common
	ForType    string `json:"for_type"`
	ForClass   string `json:"for_class"` // the class or a subclass of the entity type (CD-ICG-SUBSUMPTION); an AND with for_type
	Message    string `json:"message"`
	EnvFilter  string `json:"env_filter"`  // only evaluate in this env
	EnvExclude string `json:"env_exclude"` // skip evaluation in this env

	// entity-exists / metadata-check
	Condition string `json:"condition"` // simple key != null check; key = "metadata.<field>"

	// relation-required (check=must_have_relation)
	MustHaveRelation string `json:"must_have_relation"`
	ToType           string `json:"to_type"`
	// requires_connector (check=requires_connector): entities with an out-edge
	// to a ToType (e.g. private redis) must also have an out-edge to a ViaType
	// (e.g. vpc_connector) or they cannot reach it (reachability, EP-115).
	ViaType string `json:"via_type"`

	// cross-env-parity (check=schema_parity)
	EntityTypes  []string `json:"entity_types"`
	ReferenceEnv string   `json:"reference_env"`
	EnvsToCheck  []string `json:"envs"`

	// metadata_not_contains (check=metadata_not_contains)
	Field     string `json:"field"`
	Forbidden string `json:"forbidden"`

	// metadata_not_in (check=metadata_not_in); Required also fails an empty or absent value (CD-ICG-SA-POLICY-OF-RECORD).
	ForbiddenValues []string `json:"forbidden_values"`
	Required        bool     `json:"required"`
}

// EvalReport is the full result of evaluating all policies for an env.
// NotEvaluated lists policies that had nothing to check; Notice says so in words.
type EvalReport struct {
	Env          string
	Violations   int
	Warnings     int
	Pass         int
	Skipped      int
	Runs         []icg.ComplianceRun
	NotEvaluated []NotEvaluatedPolicy `json:"NotEvaluated,omitempty"`
	Notice       string               `json:"Notice,omitempty"`
	// Integrity lists the rules and entities that cannot be evaluated as written (CD-ICG-POLICY-FAIL-CLOSED).
	Integrity []IntegrityFinding `json:"Integrity,omitempty"`
}

// ICGEvaluator evaluates active policies against the ICG graph for an env.
type ICGEvaluator struct {
	store       icg.Store
	policyStore icg.PolicyStore
}

// NewICGEvaluator returns a ready evaluator.
func NewICGEvaluator(store icg.Store, policyStore icg.PolicyStore) *ICGEvaluator {
	return &ICGEvaluator{store: store, policyStore: policyStore}
}

// EvaluateEnv runs all active policies and the built-in validity check against the
// graph for (workspaceID, env). It persists compliance runs, updates entity statuses,
// and closes the gate on violations.
func (e *ICGEvaluator) EvaluateEnv(ctx context.Context, workspaceID, env string) (EvalReport, error) {
	results, err := e.collectEnv(ctx, workspaceID, env)
	if err != nil {
		return EvalReport{}, err
	}
	// The integrity pass runs before persist, so that its failure writes nothing.
	integrity, err := e.integrityForEnv(ctx, workspaceID, env)
	if err != nil {
		return EvalReport{}, err
	}
	report, err := e.persist(ctx, workspaceID, env, results)
	if err != nil {
		return EvalReport{}, fmt.Errorf("icg evaluator: persist: %w", err)
	}
	report.Integrity = integrity
	return report, nil
}

// collectEnv evaluates every active policy and the validity check over the env's
// current entities and edges, persisting nothing.
func (e *ICGEvaluator) collectEnv(ctx context.Context, workspaceID, env string) ([]RuleResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	policies, err := e.policyStore.ListPolicies(ctx, "", "", true)
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: list policies: %w", err)
	}

	entities, err := e.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: list entities: %w", err)
	}

	edges, err := e.store.ListEdgesByEnv(ctx, workspaceID, env)
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: list edges: %w", err)
	}

	// Build adjacency maps for O(1) relation lookups.
	edgesFrom := buildEdgesFrom(edges)

	var results []RuleResult
	for _, p := range policies {
		var spec ruleSpec
		if err := json.Unmarshal(p.Rule, &spec); err != nil {
			continue
		}
		spec.Message = coalesce(spec.Message, p.Description)

		rs := e.evalPolicy(ctx, workspaceID, env, p, spec, entities, edgesFrom)
		results = append(results, rs...)
	}
	return append(results, validityResults(entities)...), nil
}

// ─── rule dispatch ────────────────────────────────────────────────────────────

func (e *ICGEvaluator) evalPolicy(ctx context.Context, workspaceID, env string, p icg.Policy, spec ruleSpec, entities []icg.Entity, edgesFrom map[string][]icg.Edge) []RuleResult {
	if spec.EnvFilter != "" && spec.EnvFilter != env {
		return []RuleResult{{PolicyID: p.ID, Severity: p.Severity, Skipped: true, Detail: "env_filter mismatch"}}
	}
	if spec.EnvExclude != "" && spec.EnvExclude == env {
		return []RuleResult{{PolicyID: p.ID, Severity: p.Severity, Skipped: true, Detail: "env excluded"}}
	}

	switch spec.Check {
	case "must_have_relation":
		return e.evalRelationRequired(env, p, spec, entities, edgesFrom)
	case "schema_parity":
		return e.evalSchemaParity(ctx, workspaceID, env, p, spec, entities)
	case "metadata_not_contains":
		return e.evalMetadataNotContains(env, p, spec, entities)
	case "metadata_not_in":
		return e.evalMetadataNotIn(env, p, spec, entities)
	case "requires_connector":
		return e.evalRequiresConnector(env, p, spec, entities, edgesFrom)
	default:
		// entity/metadata evaluator
		return e.evalEntityOrMetadata(env, p, spec, entities)
	}
}

// ─── persistence ──────────────────────────────────────────────────────────────

func (e *ICGEvaluator) persist(ctx context.Context, workspaceID, env string, results []RuleResult) (EvalReport, error) {
	report := EvalReport{Env: env}

	// Track worst compliance status per entity.
	entityStatus := map[string]icg.ComplianceStatus{}

	for i, r := range results {
		run := icg.ComplianceRun{
			ID:          fmt.Sprintf("run-%s-%s-%s-%d", workspaceID, env, r.PolicyID, i),
			WorkspaceID: workspaceID,
			Env:         env,
			PolicyID:    r.PolicyID,
			EntityID:    r.EntityID,
			CreatedAt:   time.Now(),
		}

		if r.Skipped {
			run.Status = "skipped"
			run.Detail = r.Detail
			report.Skipped++
			if r.NotEvaluated {
				report.NotEvaluated = append(report.NotEvaluated, NotEvaluatedPolicy{Env: env, PolicyID: r.PolicyID, Reason: r.Detail})
			}
		} else if r.Pass {
			run.Status = "pass"
			report.Pass++
			if r.EntityID != "" {
				worst := worstStatus(entityStatus[r.EntityID], icg.StatusCompliant)
				entityStatus[r.EntityID] = worst
			}
		} else {
			run.Status = "fail"
			run.Detail = r.Detail
			if r.Severity == icg.SeverityViolation {
				report.Violations++
				if r.EntityID != "" {
					entityStatus[r.EntityID] = icg.StatusNonCompliant
				}
			} else {
				report.Warnings++
				if r.EntityID != "" {
					worst := worstStatus(entityStatus[r.EntityID], icg.StatusWarning)
					entityStatus[r.EntityID] = worst
				}
			}
		}

		report.Runs = append(report.Runs, run)
		_ = e.store.InsertComplianceRun(ctx, run)
	}

	// Update entity compliance statuses.
	for entityID, status := range entityStatus {
		_ = e.store.UpdateEntityCompliance(ctx, workspaceID, entityID, status)
	}

	// Close gate if any violations occurred.
	gate, _ := e.store.GetGate(ctx, workspaceID, env)
	if report.Violations > 0 {
		if gate.Status != icg.GateClosed {
			gate.WorkspaceID = workspaceID
			gate.Env = env
			gate.Status = icg.GateClosed
			gate.BlockedReason = fmt.Sprintf("%d compliance violation(s) detected", report.Violations)
			gate.UpdatedAt = time.Now()
			_ = e.store.UpsertGate(ctx, gate)
		}
	} else if gate.Status == icg.GateClosed && report.Violations == 0 {
		gate.Status = icg.GateOpen
		gate.BlockedReason = ""
		gate.UpdatedAt = time.Now()
		_ = e.store.UpsertGate(ctx, gate)
	}

	if len(report.NotEvaluated) > 0 {
		report.Notice = notEvaluatedNotice
	}
	return report, nil
}

// EvaluateEntity runs active entity/relation policies against a single
// entity within workspaceID. Schema-parity rules are skipped (they are
// env-level, not entity-level).
func (e *ICGEvaluator) EvaluateEntity(ctx context.Context, workspaceID, entityID string) (EvalReport, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return EvalReport{}, err
	}
	ent, err := e.store.GetEntity(ctx, workspaceID, entityID)
	if err != nil {
		return EvalReport{}, fmt.Errorf("icg evaluator: get entity %q: %w", entityID, err)
	}
	policies, err := e.policyStore.ListPolicies(ctx, "", "", true)
	if err != nil {
		return EvalReport{}, fmt.Errorf("icg evaluator: list policies: %w", err)
	}
	outEdges, err := e.store.ListEdgesFrom(ctx, workspaceID, entityID)
	if err != nil {
		return EvalReport{}, fmt.Errorf("icg evaluator: list edges from %q: %w", entityID, err)
	}
	edgesFrom := map[string][]icg.Edge{entityID: outEdges}
	entities := []icg.Entity{ent}
	var results []RuleResult
	for _, p := range policies {
		var spec ruleSpec
		if err := json.Unmarshal(p.Rule, &spec); err != nil {
			continue
		}
		if spec.Check == "schema_parity" {
			continue
		}
		spec.Message = coalesce(spec.Message, p.Description)
		rs := e.evalPolicy(ctx, workspaceID, ent.Env, p, spec, entities, edgesFrom)
		results = append(results, rs...)
	}
	results = append(results, validityResults(entities)...)
	// The integrity pass runs before persist, so that its failure writes nothing.
	integrity, err := e.integrityFor(ctx, entities)
	if err != nil {
		return EvalReport{}, err
	}
	report, err := e.persist(ctx, workspaceID, ent.Env, results)
	if err != nil {
		return EvalReport{}, err
	}
	report.Integrity = integrity
	return report, nil
}

// EvaluateAllEnvs discovers every env within workspaceID and evaluates each.
func (e *ICGEvaluator) EvaluateAllEnvs(ctx context.Context, workspaceID string) (EvalReport, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return EvalReport{}, err
	}
	all, err := e.store.ListEntities(ctx, workspaceID, "", "", "")
	if err != nil {
		return EvalReport{}, fmt.Errorf("icg evaluator: list all entities: %w", err)
	}
	envSet := map[string]bool{}
	for _, ent := range all {
		envSet[ent.Env] = true
	}
	combined := EvalReport{Env: "all"}
	for env := range envSet {
		r, err := e.EvaluateEnv(ctx, workspaceID, env)
		if err != nil {
			return EvalReport{}, err
		}
		combined.Violations += r.Violations
		combined.Warnings += r.Warnings
		combined.Pass += r.Pass
		combined.Skipped += r.Skipped
		combined.Runs = append(combined.Runs, r.Runs...)
		combined.NotEvaluated = append(combined.NotEvaluated, r.NotEvaluated...)
		combined.Integrity = sortFindings(append(combined.Integrity, r.Integrity...))
	}
	if len(combined.NotEvaluated) > 0 {
		combined.Notice = notEvaluatedNotice
	}
	return combined, nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func buildEdgesFrom(edges []icg.Edge) map[string][]icg.Edge {
	m := map[string][]icg.Edge{}
	for _, e := range edges {
		m[e.FromID] = append(m[e.FromID], e)
	}
	return m
}

func worstStatus(current, candidate icg.ComplianceStatus) icg.ComplianceStatus {
	rank := map[icg.ComplianceStatus]int{
		icg.StatusUnknown:      0,
		icg.StatusCompliant:    1,
		icg.StatusWarning:      2,
		icg.StatusNonCompliant: 3,
	}
	if rank[candidate] > rank[current] {
		return candidate
	}
	return current
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
