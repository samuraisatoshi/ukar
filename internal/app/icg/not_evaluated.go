package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// NotEvaluatedPolicy names a policy that checked nothing because the env holds
// nothing it applies to. Zero violations from such a policy is not compliance.
type NotEvaluatedPolicy struct {
	Env      string `json:"env"`
	PolicyID string `json:"policy_id"`
	Reason   string `json:"reason"`
}

// notEvaluatedNotice is the sentence a report carries when it lists any.
const notEvaluatedNotice = "Some policies were not evaluated because the graph holds nothing they apply to; zero violations does not mean compliant for those."

// notEvaluated builds the result for a policy with nothing to evaluate in the
// env. It is distinct from the skips for env filters and a missing reference env.
func notEvaluated(p icg.Policy, reason string) RuleResult {
	return RuleResult{PolicyID: p.ID, Severity: p.Severity, Skipped: true, NotEvaluated: true, Detail: reason}
}

func noEntitiesReason(forType string) string {
	if forType == "" {
		return "no entities in env"
	}
	return fmt.Sprintf("no entities of type %q in env", forType)
}

// notEvaluatedIn runs every active policy over the env's current entities, with
// nothing persisted, and returns the ones that had nothing to evaluate.
func (e *ICGEvaluator) notEvaluatedIn(ctx context.Context, workspaceID, env string) ([]NotEvaluatedPolicy, error) {
	results, err := e.collectEnv(ctx, workspaceID, env)
	if err != nil {
		return nil, err
	}
	var out []NotEvaluatedPolicy
	for _, r := range results {
		if r.NotEvaluated {
			out = append(out, NotEvaluatedPolicy{Env: env, PolicyID: r.PolicyID, Reason: r.Detail})
		}
	}
	return out, nil
}

// integritySections computes the unsound entities and the policies not evaluated from the graph
// as it is now (not from stored runs), for env or for every env when env is empty.
func (s *Service) integritySections(ctx context.Context, workspaceID, env string) ([]InvalidEntity, []NotEvaluatedPolicy, error) {
	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return nil, nil, err
	}
	envs := []string{env}
	if env == "" {
		seen := map[string]bool{}
		envs = nil
		for _, ent := range entities {
			if !seen[ent.Env] {
				seen[ent.Env] = true
				envs = append(envs, ent.Env)
			}
		}
	}
	ev := NewICGEvaluator(s.store, s.policyStore)
	not := []NotEvaluatedPolicy{}
	for _, en := range envs {
		list, err := ev.notEvaluatedIn(ctx, workspaceID, en)
		if err != nil {
			return nil, nil, err
		}
		not = append(not, list...)
	}
	return invalidEntities(entities), not, nil
}
