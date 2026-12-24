package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ─── Compliance evaluation ──────────────────────────────────────────────────

// ComplianceEval triggers evaluation for a specific env, entity_id, or all
// envs within workspaceID.
func (s *Service) ComplianceEval(ctx context.Context, workspaceID, sessionID, env, entityID string) (EvalReport, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return EvalReport{}, err
	}
	ev := NewICGEvaluator(s.store, s.policyStore)
	var report EvalReport
	var err error
	switch {
	case entityID != "":
		report, err = ev.EvaluateEntity(ctx, workspaceID, entityID)
	case env != "":
		report, err = ev.EvaluateEnv(ctx, workspaceID, env)
	default:
		report, err = ev.EvaluateAllEnvs(ctx, workspaceID)
	}
	if err != nil {
		return EvalReport{}, err
	}
	// Auto-reopen gate when compliance is restored (specific env only).
	if env != "" && report.Violations == 0 {
		if gate, gErr := s.store.GetGate(ctx, workspaceID, env); gErr == nil && gate.Status == icg.GateClosed {
			_ = s.store.UpsertGate(ctx, icg.Gate{WorkspaceID: workspaceID, Env: env, Status: icg.GateOpen})
		}
	}
	if sessionID != "" {
		_ = s.recordCheck(ctx, workspaceID, sessionID, coalesce(env, "all"), "compliance-eval")
	}
	return report, nil
}

// GroupedEntry is one bucket in a grouped compliance report.
type GroupedEntry struct {
	Env      string   `json:"env"`
	Domain   string   `json:"domain"`
	PolicyID string   `json:"policy_id"`
	Severity string   `json:"severity"`
	Count    int      `json:"count"`
	Details  []string `json:"details,omitempty"`
}

// GroupedReport is the read-only compliance summary grouped by severity. The last
// three fields come from the graph as it is now, not from stored runs.
type GroupedReport struct {
	Violations      []GroupedEntry       `json:"violations"`
	Warnings        []GroupedEntry       `json:"warnings"`
	Total           int                  `json:"total"`
	InvalidEntities []InvalidEntity      `json:"invalid_entities"`
	NotEvaluated    []NotEvaluatedPolicy `json:"not_evaluated"`
	Notice          string               `json:"notice,omitempty"`
	// Integrity lists the rules and entities that cannot be evaluated as written (CD-ICG-POLICY-FAIL-CLOSED).
	Integrity []IntegrityFinding `json:"integrity,omitempty"`
}

// ComplianceReport reads recent runs from the store and groups them by severity→env→domain.
func (s *Service) ComplianceReport(ctx context.Context, workspaceID, sessionID, env string) (GroupedReport, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return GroupedReport{}, err
	}
	runs, err := s.store.ListComplianceRuns(ctx, workspaceID, env, 500)
	if err != nil {
		return GroupedReport{}, err
	}
	policies, _ := s.policyStore.ListPolicies(ctx, "", "", false)
	pDomain := map[string]string{}
	pSeverity := map[string]string{}
	for _, p := range policies {
		pDomain[p.ID] = string(p.Domain)
		pSeverity[p.ID] = string(p.Severity)
	}
	type key struct{ sev, env, domain, policy string }
	groups := map[key]*GroupedEntry{}
	for _, run := range runs {
		if run.Status != "fail" {
			continue
		}
		sev := pSeverity[run.PolicyID]
		dom := pDomain[run.PolicyID]
		if run.PolicyID == icg.EntityValidityPolicyID { // built-in check, not a stored policy
			sev, dom = string(icg.SeverityWarning), "integrity"
		}
		k := key{sev, run.Env, dom, run.PolicyID}
		if _, ok := groups[k]; !ok {
			groups[k] = &GroupedEntry{Env: run.Env, Domain: dom, PolicyID: run.PolicyID, Severity: sev}
		}
		groups[k].Count++
		if run.Detail != "" {
			groups[k].Details = append(groups[k].Details, run.Detail)
		}
	}
	var report GroupedReport
	for _, entry := range groups {
		report.Total++
		if entry.Severity == string(icg.SeverityViolation) {
			report.Violations = append(report.Violations, *entry)
		} else {
			report.Warnings = append(report.Warnings, *entry)
		}
	}
	invalid, notEval, err := s.integritySections(ctx, workspaceID, env)
	if err != nil {
		return GroupedReport{}, err
	}
	report.InvalidEntities, report.NotEvaluated = invalid, notEval
	if report.Integrity, err = NewICGEvaluator(s.store, s.policyStore).integrityForEnv(ctx, workspaceID, env); err != nil {
		return GroupedReport{}, err
	}
	if len(notEval) > 0 {
		report.Notice = notEvaluatedNotice
	}
	if sessionID != "" {
		_ = s.recordCheck(ctx, workspaceID, sessionID, env, "compliance-report")
	}
	return report, nil
}

// GraphDiffResult is the comparison of two envs within the same workspace.
type GraphDiffResult struct {
	EnvA    string   `json:"env_a"`
	EnvB    string   `json:"env_b"`
	OnlyInA []string `json:"only_in_a"`
	OnlyInB []string `json:"only_in_b"`
}

// GraphDiff compares entity type:name sets between two envs of workspaceID.
func (s *Service) GraphDiff(ctx context.Context, workspaceID, envA, envB string) (GraphDiffResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return GraphDiffResult{}, err
	}
	entA, err := s.store.ListEntities(ctx, workspaceID, envA, "", "")
	if err != nil {
		return GraphDiffResult{}, err
	}
	entB, err := s.store.ListEntities(ctx, workspaceID, envB, "", "")
	if err != nil {
		return GraphDiffResult{}, err
	}
	keysA := map[string]bool{}
	for _, e := range entA {
		keysA[e.TypeID+":"+e.Name] = true
	}
	keysB := map[string]bool{}
	for _, e := range entB {
		keysB[e.TypeID+":"+e.Name] = true
	}
	var onlyA, onlyB []string
	for k := range keysA {
		if !keysB[k] {
			onlyA = append(onlyA, k)
		}
	}
	for k := range keysB {
		if !keysA[k] {
			onlyB = append(onlyB, k)
		}
	}
	return GraphDiffResult{EnvA: envA, EnvB: envB, OnlyInA: onlyA, OnlyInB: onlyB}, nil
}

// ─── Policy management ──────────────────────────────────────────────────────
// Global catalog, intentionally not workspace-scoped (see icg.Store).

func (s *Service) AddPolicy(ctx context.Context, p icg.Policy) error {
	if p.ID == "" || p.Domain == "" || p.Severity == "" || len(p.Rule) == 0 {
		return fmt.Errorf("icg: id, domain, severity, rule are required")
	}
	if p.Active == false && len(p.Rule) > 0 {
		// Default to active on creation.
		p.Active = true
	}
	if err := s.validatePolicyRuleRefs(ctx, p.Rule); err != nil {
		return err
	}
	if err := s.policyStore.AddPolicy(ctx, p); err != nil {
		return err
	}
	s.invalidatePlansForPolicy(ctx, p.ID)
	return nil
}

func (s *Service) ListPolicies(ctx context.Context, domain icg.PolicyDomain, severity icg.PolicySeverity, activeOnly bool) ([]icg.Policy, error) {
	return s.policyStore.ListPolicies(ctx, domain, severity, activeOnly)
}

func (s *Service) DeactivatePolicy(ctx context.Context, id string) error {
	if err := s.policyStore.DeactivatePolicy(ctx, id); err != nil {
		return err
	}
	s.invalidatePlansForPolicy(ctx, id)
	return nil
}
