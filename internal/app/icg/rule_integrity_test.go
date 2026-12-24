package icgapp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func kindsOf(fs []IntegrityFinding) string {
	var ks []string
	for _, f := range fs {
		if f.Status != IntegrityStatus {
			ks = append(ks, "BAD-STATUS:"+f.Status)
		}
		ks = append(ks, f.Kind)
	}
	return strings.Join(ks, ",")
}

// TestRuleIntegrityRuleShapes uses the shapes of the 11 active rules of the store, plus broken rules.
func TestRuleIntegrityRuleShapes(t *testing.T) {
	cases := []struct {
		name, rule, want string
	}{
		{"metadata_not_contains complete", `{"check":"metadata_not_contains","for_type":"bucket","field":"project","forbidden":"legacy"}`, ""},
		{"metadata_not_in with required", `{"check":"metadata_not_in","for_type":"service","field":"service_account","forbidden_values":["shared"],"required":true}`, ""},
		{"metadata_not_in with only field", `{"check":"metadata_not_in","field":"role"}`, KindMissingField},
		{"schema_parity complete", `{"check":"schema_parity","entity_types":["cloud_run_service"],"reference_env":"prod"}`, ""},
		{"requires_connector complete", `{"check":"requires_connector","to_type":"redis","via_type":"vpc_connector"}`, ""},
		{"must_have_relation complete", `{"check":"must_have_relation","for_type":"load_balancer","env_exclude":"dev","must_have_relation":"protected-by"}`, ""},
		{"must_have_relation with a condition and no relation", `{"check":"must_have_relation","for_type":"iam_binding","condition":"from_env == to_env"}`, KindMissingField + "," + KindConditionIgnored},
		{"presence conjunction on one key", `{"for_type":"service","condition":"metadata.vpc_connector != null && metadata.vpc_connector != \"\"","env_filter":"prod"}`, ""},
		{"presence conjunction on two keys", `{"condition":"metadata.crs_exclusion_regex != null && metadata.crs_exclusion_regex != \"\" && metadata.ssot != null"}`, KindConditionPartial},
		{"negated left side", `{"for_type":"config_param","condition":"!metadata.is_secret_ref && metadata.value_pattern != null"}`, KindConditionEmptyKey},
		{"no condition", `{"for_type":"service"}`, ""},
		{"bad JSON", `{`, KindBadRuleJSON},
		{"wrong field type", `{"for_type":5}`, KindBadRuleJSON},
		{"unknown check", `{"check":"must_be_encrypted","for_type":"bucket"}`, KindUnknownCheck},
		{"unknown check with a bad condition", `{"check":"x","condition":"metadata.a == 1"}`, KindUnknownCheck + "," + KindConditionUnsupported},
		{"unknown key", `{"check":"metadata_not_contains","field":"project","forbiden":"legacy"}`, KindUnknownRuleKey + "," + KindMissingField},
		{"right side ignored", `{"condition":"metadata.tier != \"prod\""}`, KindConditionUnsupported},
		{"dotted key", `{"condition":"metadata.labels.team != null"}`, KindConditionUnsupported},
		{"no != operator", `{"condition":"metadata.public == false"}`, KindConditionUnsupported},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := kindsOf(RuleIntegrity(icg.Policy{ID: "p", Rule: json.RawMessage(tc.rule)}))
			if got != tc.want {
				t.Fatalf("want %q, got %q", tc.want, got)
			}
		})
	}
}

// TestSchemaFindings proves the hand-written schema subset and that an unchecked keyword is reported.
func TestSchemaFindings(t *testing.T) {
	types := []icg.EntityType{
		{ID: "secret", MetadataSchema: json.RawMessage(`{"type":"object","required":["owner"],"properties":{"owner":{"type":"string"},"versions":{"type":"integer","minimum":1}},"minProperties":1}`)},
		{ID: "bucket", MetadataSchema: json.RawMessage(`{}`)},
	}
	entities := []icg.Entity{
		{ID: "dev:secret:ok", TypeID: "secret", Env: "dev", Metadata: json.RawMessage(`{"owner":"team","versions":2}`)},
		{ID: "dev:secret:bad", TypeID: "secret", Env: "dev", Metadata: json.RawMessage(`{"versions":"two"}`)},
		{ID: "dev:bucket:any", TypeID: "bucket", Env: "dev", Metadata: json.RawMessage(`{"x":1}`)},
	}
	got := sortFindings(SchemaFindings(types, entities))
	var lines []string
	for _, f := range got {
		lines = append(lines, f.Kind+"|"+f.EntityID+"|"+f.Reason)
	}
	want := []string{
		KindMetadataSchemaUnsupported + "||property \"versions\" keyword \"minimum\" is not checked",
		KindMetadataSchemaUnsupported + "||schema keyword \"minProperties\" is not checked",
		KindMetadataSchemaMismatch + "|dev:secret:bad|key \"versions\" is string, schema wants integer",
		KindMetadataSchemaMismatch + "|dev:secret:bad|required key \"owner\" is missing",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("want\n%s\ngot\n%s", strings.Join(want, "\n"), strings.Join(lines, "\n"))
	}
}
