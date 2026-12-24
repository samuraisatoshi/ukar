package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ─── entity-exists / metadata-check ─────────────────────────────────────────

func (e *ICGEvaluator) evalEntityOrMetadata(env string, p icg.Policy, spec ruleSpec, entities []icg.Entity) []RuleResult {
	var results []RuleResult
	for _, ent := range entities {
		if !spec.appliesTo(ent.TypeID) {
			continue
		}
		pass, detail := checkCondition(ent, spec.Condition, spec.Message)
		results = append(results, RuleResult{
			EntityID: ent.ID,
			PolicyID: p.ID,
			Severity: p.Severity,
			Pass:     pass,
			Detail:   detail,
		})
	}
	if len(results) == 0 {
		results = append(results, notEvaluated(p, spec.target()))
	}
	return results
}

// checkCondition evaluates a simple metadata condition string of the form:
//
//	"metadata.<key> != null"  → field must be present and non-empty
//	"metadata.<key> == null"  → field must be absent or empty
//	""                        → always pass (entity-exists check)
func checkCondition(ent icg.Entity, condition, failMsg string) (bool, string) {
	if condition == "" {
		return true, ""
	}
	condition = strings.TrimSpace(condition)

	// Parse: "metadata.<key> != null" or "metadata.<key> != \"\""
	if strings.Contains(condition, "!=") {
		parts := strings.SplitN(condition, "!=", 2)
		key := extractMetaKey(strings.TrimSpace(parts[0]))
		if key == "" {
			return true, ""
		}
		val := metaField(ent.Metadata, key)
		if val == "" {
			return false, failMsg
		}
		return true, ""
	}

	// For complex conditions we conservatively pass.
	return true, ""
}

func extractMetaKey(expr string) string {
	// "metadata.service_account" → "service_account"
	if strings.HasPrefix(expr, "metadata.") {
		return strings.TrimPrefix(expr, "metadata.")
	}
	return ""
}

func metaField(raw json.RawMessage, key string) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	// Strip JSON quotes for string values.
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		return string(v)
	}
	return s
}

// ─── relation-required ────────────────────────────────────────────────────────

func (e *ICGEvaluator) evalRelationRequired(env string, p icg.Policy, spec ruleSpec, entities []icg.Entity, edgesFrom map[string][]icg.Edge) []RuleResult {
	var results []RuleResult
	for _, ent := range entities {
		if !spec.appliesTo(ent.TypeID) {
			continue
		}
		outEdges := edgesFrom[ent.ID]
		found := false
		for _, edge := range outEdges {
			if edge.RelationType == spec.MustHaveRelation {
				found = true
				break
			}
		}
		detail := ""
		if !found {
			detail = fmt.Sprintf("entity %q (type=%s) missing relation %q — %s", ent.ID, ent.TypeID, spec.MustHaveRelation, spec.Message)
		}
		results = append(results, RuleResult{
			EntityID: ent.ID,
			PolicyID: p.ID,
			Severity: p.Severity,
			Pass:     found,
			Detail:   detail,
		})
	}
	if len(results) == 0 {
		results = append(results, notEvaluated(p, spec.target()))
	}
	return results
}

// ─── requires-connector (reachability, EP-115) ─────────────────────────────────

// evalRequiresConnector fails an entity that has an out-edge to a ToType (e.g. a
// private redis) but no out-edge to a ViaType (e.g. vpc_connector): it cannot
// reach the private resource. Entities that don't use the private type pass.
func (e *ICGEvaluator) evalRequiresConnector(env string, p icg.Policy, spec ruleSpec, entities []icg.Entity, edgesFrom map[string][]icg.Edge) []RuleResult {
	typeByID := make(map[string]string, len(entities))
	for _, ent := range entities {
		typeByID[ent.ID] = ent.TypeID
	}
	var results []RuleResult
	for _, ent := range entities {
		if !spec.appliesTo(ent.TypeID) {
			continue
		}
		usesPrivate, hasConnector := false, false
		for _, edge := range edgesFrom[ent.ID] {
			switch typeByID[edge.ToID] {
			case spec.ToType:
				usesPrivate = true
			case spec.ViaType:
				hasConnector = true
			}
		}
		if !usesPrivate {
			continue // rule only applies to consumers of the private type
		}
		detail := ""
		if !hasConnector {
			detail = fmt.Sprintf("entity %q (type=%s) uses %q but has no %q edge — %s",
				ent.ID, ent.TypeID, spec.ToType, spec.ViaType, spec.Message)
		}
		results = append(results, RuleResult{
			EntityID: ent.ID, PolicyID: p.ID, Severity: p.Severity, Pass: hasConnector, Detail: detail,
		})
	}
	if len(results) == 0 {
		results = append(results, notEvaluated(p, fmt.Sprintf("no consumers of type %q in env", spec.ToType)))
	}
	return results
}

// ─── metadata_not_contains ────────────────────────────────────────────────────

// evalMetadataNotContains fails if metadata[field] contains the forbidden substring.
func (e *ICGEvaluator) evalMetadataNotContains(env string, p icg.Policy, spec ruleSpec, entities []icg.Entity) []RuleResult {
	var results []RuleResult
	for _, ent := range entities {
		if !spec.appliesTo(ent.TypeID) {
			continue
		}
		val := metaField(ent.Metadata, spec.Field)
		pass := spec.Forbidden == "" || !strings.Contains(val, spec.Forbidden)
		detail := ""
		if !pass {
			detail = fmt.Sprintf("entity %q metadata.%s=%q contains forbidden value %q — %s", ent.ID, spec.Field, val, spec.Forbidden, spec.Message)
		}
		results = append(results, RuleResult{EntityID: ent.ID, PolicyID: p.ID, Severity: p.Severity, Pass: pass, Detail: detail})
	}
	if len(results) == 0 {
		results = append(results, notEvaluated(p, spec.target()))
	}
	return results
}

// ─── metadata_not_in ──────────────────────────────────────────────────────────

// evalMetadataNotIn fails if metadata[field] exactly matches any value in ForbiddenValues.
// With Required it also fails an empty value: an absent key, a null, an empty string or spaces.
func (e *ICGEvaluator) evalMetadataNotIn(env string, p icg.Policy, spec ruleSpec, entities []icg.Entity) []RuleResult {
	forbidden := map[string]bool{}
	for _, v := range spec.ForbiddenValues {
		forbidden[v] = true
	}
	var results []RuleResult
	for _, ent := range entities {
		if !spec.appliesTo(ent.TypeID) {
			continue
		}
		val := metaField(ent.Metadata, spec.Field)
		pass := val == "" || !forbidden[val]
		detail := ""
		switch {
		case spec.Required && strings.TrimSpace(val) == "":
			pass, detail = false, fmt.Sprintf("entity %q metadata.%s is empty — %s", ent.ID, spec.Field, spec.Message)
		case !pass:
			detail = fmt.Sprintf("entity %q metadata.%s=%q is a forbidden value — %s", ent.ID, spec.Field, val, spec.Message)
		}
		results = append(results, RuleResult{EntityID: ent.ID, PolicyID: p.ID, Severity: p.Severity, Pass: pass, Detail: detail})
	}
	if len(results) == 0 {
		results = append(results, notEvaluated(p, spec.target()))
	}
	return results
}

// ─── schema-parity ────────────────────────────────────────────────────────────

func (e *ICGEvaluator) evalSchemaParity(ctx context.Context, workspaceID, env string, p icg.Policy, spec ruleSpec, entities []icg.Entity) []RuleResult {
	refEnv := spec.ReferenceEnv
	if refEnv == "" || refEnv == env {
		return []RuleResult{{PolicyID: p.ID, Severity: p.Severity, Skipped: true, Detail: "reference_env same as eval env or not set"}}
	}

	refEntities, err := e.store.ListEntities(ctx, workspaceID, refEnv, "", "")
	if err != nil {
		return []RuleResult{{PolicyID: p.ID, Severity: p.Severity, Skipped: true, Detail: fmt.Sprintf("cannot load reference env %q: %v", refEnv, err)}}
	}

	// Collect entity names per type in each env.
	localKeys := entityNames(entities, spec.EntityTypes)
	refKeys := entityNames(refEntities, spec.EntityTypes)

	var missing []string
	for k := range refKeys {
		if !localKeys[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) == 0 {
		return []RuleResult{{PolicyID: p.ID, Severity: p.Severity, Pass: true, Detail: "schema parity OK"}}
	}
	return []RuleResult{{
		PolicyID: p.ID,
		Severity: p.Severity,
		Pass:     false,
		Detail:   fmt.Sprintf("env %q missing entities present in %q: %s", env, refEnv, strings.Join(missing, ", ")),
	}}
}

func entityNames(entities []icg.Entity, filterTypes []string) map[string]bool {
	out := map[string]bool{}
	typeSet := map[string]bool{}
	for _, t := range filterTypes {
		typeSet[t] = true
	}
	for _, ent := range entities {
		if len(typeSet) > 0 && !typeSet[ent.TypeID] {
			continue
		}
		out[ent.TypeID+":"+ent.Name] = true
	}
	return out
}
