package icgapp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// IntegrityStatus is the verdict of each integrity finding: the rule or the entity was not evaluated.
// A finding never passes. The rules are in obsidian-vault/12-Scope-Docs/CD-ICG-POLICY-FAIL-CLOSED.md.
const IntegrityStatus = "not_evaluated"

// Integrity finding kinds.
const (
	KindBadRuleJSON               = "bad_rule_json"
	KindUnknownCheck              = "unknown_check"
	KindUnknownRuleKey            = "unknown_rule_key"
	KindMissingField              = "missing_field"
	KindConditionEmptyKey         = "condition_empty_key"
	KindConditionUnsupported      = "condition_unsupported"
	KindConditionPartial          = "condition_partial"
	KindConditionIgnored          = "condition_ignored"
	KindMetadataSchemaMismatch    = "metadata_schema_mismatch"
	KindMetadataSchemaUnsupported = "metadata_schema_unsupported"
)

// IntegrityFinding is one rule or entity that the evaluator cannot judge as written.
// It is reported in its own section and never changes a run, a count, an entity status or the gate.
type IntegrityFinding struct {
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	PolicyID string `json:"policy_id,omitempty"`
	TypeID   string `json:"type_id,omitempty"`
	EntityID string `json:"entity_id,omitempty"`
	Env      string `json:"env,omitempty"`
	Reason   string `json:"reason"`
}

// knownChecks are the check values with an evaluator; "" is the entity and metadata evaluator.
var knownChecks = map[string]bool{
	"": true, "must_have_relation": true, "schema_parity": true,
	"metadata_not_contains": true, "metadata_not_in": true, "requires_connector": true,
}

// knownRuleKeys are the JSON keys that ruleSpec reads.
var knownRuleKeys = func() map[string]bool {
	keys := map[string]bool{}
	t := reflect.TypeOf(ruleSpec{})
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}()

var (
	presenceTerm = regexp.MustCompile(`^metadata\.([A-Za-z0-9_-]+)\s*!=\s*(null|"")$`)
	plainMetaKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// RuleIntegrity reads one policy rule the way the evaluator reads it and lists each part the evaluator cannot judge.
// It is pure. It never changes how the evaluator runs the rule.
func RuleIntegrity(p icg.Policy) []IntegrityFinding {
	add := func(out []IntegrityFinding, kind, reason string) []IntegrityFinding {
		return append(out, IntegrityFinding{Kind: kind, Status: IntegrityStatus, PolicyID: p.ID, Reason: reason})
	}
	var spec ruleSpec
	if err := json.Unmarshal(p.Rule, &spec); err != nil {
		return add(nil, KindBadRuleJSON, "the evaluator skips this rule: "+err.Error())
	}
	var out []IntegrityFinding
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(p.Rule, &raw); err == nil {
		for _, k := range sortedRuleKeys(raw) {
			if !knownRuleKeys[k] {
				out = add(out, KindUnknownRuleKey, fmt.Sprintf("key %q is not read by the evaluator", k))
			}
		}
	}
	out = append(out, classIntegrity(p, spec)...)
	if !knownChecks[spec.Check] {
		out = add(out, KindUnknownCheck, fmt.Sprintf("check %q has no evaluator; the entity and metadata evaluator runs instead", spec.Check))
	}
	if field := missingField(spec); field != "" {
		out = add(out, KindMissingField, fmt.Sprintf("check %q needs %s", spec.Check, field))
	}
	if knownChecks[spec.Check] && spec.Check != "" {
		if strings.TrimSpace(spec.Condition) != "" {
			out = add(out, KindConditionIgnored, fmt.Sprintf("check %q does not read condition %q", spec.Check, spec.Condition))
		}
		return out
	}
	if kind, reason := conditionIntegrity(spec.Condition); kind != "" {
		out = add(out, kind, reason)
	}
	return out
}

func sortedRuleKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// missingField names the field that a known check needs and the rule does not give.
func missingField(spec ruleSpec) string {
	switch spec.Check {
	case "must_have_relation":
		if spec.MustHaveRelation == "" {
			return "must_have_relation"
		}
	case "schema_parity":
		if len(spec.EntityTypes) == 0 || spec.ReferenceEnv == "" {
			return "entity_types and reference_env"
		}
	case "metadata_not_contains":
		if spec.Field == "" || spec.Forbidden == "" {
			return "field and forbidden"
		}
	case "metadata_not_in":
		if spec.Field == "" || (len(spec.ForbiddenValues) == 0 && !spec.Required) {
			return "field and forbidden_values or required"
		}
	case "requires_connector":
		if spec.ToType == "" || spec.ViaType == "" {
			return "to_type and via_type"
		}
	}
	return ""
}

// conditionIntegrity copies how checkCondition reads a condition.
// checkCondition splits at the first "!=" and checks only that the left metadata key is present.
// Only a conjunction of presence terms on that same key is evaluated in full.
func conditionIntegrity(condition string) (kind, reason string) {
	c := strings.TrimSpace(condition)
	if c == "" {
		return "", ""
	}
	if !strings.Contains(c, "!=") {
		return KindConditionUnsupported, fmt.Sprintf("condition %q has no != operator; the evaluator passes every entity", c)
	}
	left, _, _ := strings.Cut(c, "!=")
	key := extractMetaKey(strings.TrimSpace(left))
	if key == "" {
		return KindConditionEmptyKey, fmt.Sprintf("left side %q is not metadata.<key>; the evaluator passes every entity", strings.TrimSpace(left))
	}
	if !plainMetaKey.MatchString(key) {
		return KindConditionUnsupported, fmt.Sprintf("key %q is not a plain metadata key; the evaluator looks it up as one literal key", key)
	}
	terms := strings.Split(c, "&&")
	if m := presenceTerm.FindStringSubmatch(strings.TrimSpace(terms[0])); m == nil {
		return KindConditionUnsupported, fmt.Sprintf("term %q is read as a presence check of metadata.%s; its right side is ignored", strings.TrimSpace(terms[0]), key)
	}
	var ignored []string
	for _, term := range terms[1:] {
		t := strings.TrimSpace(term)
		if m := presenceTerm.FindStringSubmatch(t); m == nil || m[1] != key {
			ignored = append(ignored, t)
		}
	}
	if len(ignored) > 0 {
		return KindConditionPartial, fmt.Sprintf("only the presence of metadata.%s is checked; ignored: %s", key, strings.Join(ignored, " && "))
	}
	return "", ""
}

// sortFindings removes duplicates and gives a stable order.
func sortFindings(in []IntegrityFinding) []IntegrityFinding {
	seen := map[IntegrityFinding]bool{}
	out := make([]IntegrityFinding, 0, len(in))
	for _, f := range in {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, pair := range [][2]string{{a.PolicyID, b.PolicyID}, {a.TypeID, b.TypeID}, {a.Env, b.Env}, {a.EntityID, b.EntityID}, {a.Kind, b.Kind}, {a.Reason, b.Reason}} {
			if pair[0] != pair[1] {
				return pair[0] < pair[1]
			}
		}
		return false
	})
	return out
}
