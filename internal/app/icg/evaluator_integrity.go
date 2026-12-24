package icgapp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// integrityFor computes the integrity section for entities in a separate pass.
// It reads the active policies and the entity types. It writes nothing and never changes a run, a count, an entity status or the gate.
func (e *ICGEvaluator) integrityFor(ctx context.Context, entities []icg.Entity) ([]IntegrityFinding, error) {
	policies, err := e.policyStore.ListPolicies(ctx, "", "", true)
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: integrity: list policies: %w", err)
	}
	types, err := e.store.ListEntityTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: integrity: list entity types: %w", err)
	}
	var out []IntegrityFinding
	usesClass := false
	for _, p := range policies {
		out = append(out, RuleIntegrity(p)...)
		var spec ruleSpec
		usesClass = usesClass || (json.Unmarshal(p.Rule, &spec) == nil && spec.ForClass != "")
	}
	out = append(out, SchemaFindings(types, entities)...)
	if usesClass {
		out = append(out, unmappedTypes(entities)...)
	}
	return sortFindings(out), nil
}

// integrityForEnv is integrityFor over the current entities of one env, or of every env when env is empty.
func (e *ICGEvaluator) integrityForEnv(ctx context.Context, workspaceID, env string) ([]IntegrityFinding, error) {
	entities, err := e.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return nil, fmt.Errorf("icg evaluator: integrity: list entities: %w", err)
	}
	return e.integrityFor(ctx, entities)
}
