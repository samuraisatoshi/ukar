package icgapp

// evaluator_readonly.go — evaluate the ICG policies with no write (CD-SECSURF-EVALUATOR).
// The security surface gate reuses this rule engine. It never calls EvaluateEnv, which saves runs,
// entity compliance and gates.

import (
	"context"
	"fmt"
	"sort"
)

// EnvRuleResult is a rule result with the env that it was evaluated in.
type EnvRuleResult struct {
	Env string
	RuleResult
}

// CollectAllEnvs evaluates every active policy in every env of the workspace, in sorted env order,
// and writes nothing. It also gives the number of entities of the workspace.
func (e *ICGEvaluator) CollectAllEnvs(ctx context.Context, workspaceID string) ([]EnvRuleResult, int, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, 0, err
	}
	all, err := e.store.ListEntities(ctx, workspaceID, "", "", "")
	if err != nil {
		return nil, 0, fmt.Errorf("icg evaluator: read only: list entities of %s: %w", workspaceID, err)
	}
	envSet := map[string]bool{}
	for _, ent := range all {
		envSet[ent.Env] = true
	}
	envs := make([]string, 0, len(envSet))
	for env := range envSet {
		envs = append(envs, env)
	}
	sort.Strings(envs)
	var out []EnvRuleResult
	for _, env := range envs {
		rs, err := e.collectEnv(ctx, workspaceID, env)
		if err != nil {
			return nil, 0, fmt.Errorf("icg evaluator: read only: env %s: %w", env, err)
		}
		for _, r := range rs {
			out = append(out, EnvRuleResult{Env: env, RuleResult: r})
		}
	}
	return out, len(all), nil
}

// ActivePolicyIDs gives the ids of the active policies.
func (e *ICGEvaluator) ActivePolicyIDs(ctx context.Context) (map[string]bool, error) {
	ps, err := e.policyStore.ListPolicies(ctx, "", "", true)
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: read only: list policies: %w", err)
	}
	ids := make(map[string]bool, len(ps))
	for _, p := range ps {
		ids[p.ID] = true
	}
	return ids, nil
}
