package icg

import (
	"encoding/json"
	"testing"
)

func TestResolveValues_DerivesFromGraph(t *testing.T) {
	entities := []Entity{
		{ID: "prod:vpc_connector:conn", TypeID: "vpc_connector", Name: "acme-api-connector"},
		{ID: "prod:nat:nat1", TypeID: "nat", Name: "nat1", Metadata: json.RawMessage(`{"address":"34.1.2.3"}`)},
		{ID: "prod:redis:cache", TypeID: "redis", Name: "cache", Metadata: json.RawMessage(`{"host":"10.189.81.83"}`)},
	}
	sources := []ValueSource{
		{Key: "VPC_CONNECTOR", FromType: "vpc_connector", OutputField: "name"},
		{Key: "CLOUD_NAT_IP", FromType: "nat", OutputField: "address"},
		{Key: "REDIS_HOST", FromType: "redis", OutputField: "host"},
		{Key: "MISSING_ONE", FromType: "absent_type", OutputField: "name"},
	}
	r := ResolveValues(sources, entities)

	if r.Resolved["VPC_CONNECTOR"] != "acme-api-connector" {
		t.Errorf("VPC_CONNECTOR = %q", r.Resolved["VPC_CONNECTOR"])
	}
	if r.Resolved["CLOUD_NAT_IP"] != "34.1.2.3" {
		t.Errorf("CLOUD_NAT_IP = %q", r.Resolved["CLOUD_NAT_IP"])
	}
	if r.Resolved["REDIS_HOST"] != "10.189.81.83" {
		t.Errorf("REDIS_HOST = %q", r.Resolved["REDIS_HOST"])
	}
	if len(r.Resolved) != 3 {
		t.Errorf("want 3 resolved keys, got %d", len(r.Resolved))
	}
	if len(r.Unresolved) != 1 || r.Unresolved[0] != "MISSING_ONE" {
		t.Errorf("unresolved = %v, want [MISSING_ONE]", r.Unresolved)
	}
}

func TestResolveValues_FromNameDisambiguates(t *testing.T) {
	entities := []Entity{
		{ID: "a", TypeID: "vpc_connector", Name: "conn-a"},
		{ID: "b", TypeID: "vpc_connector", Name: "conn-b"},
	}
	r := ResolveValues([]ValueSource{{Key: "C", FromType: "vpc_connector", FromName: "conn-b", OutputField: "name"}}, entities)
	if r.Resolved["C"] != "conn-b" {
		t.Errorf("FromName disambiguation failed: %q", r.Resolved["C"])
	}
}

func TestRequiredKeyViolations_FlagsUnresolvedRequired(t *testing.T) {
	res := Resolution{
		Resolved:   map[string]string{"VPC_CONNECTOR": "conn"},
		Unresolved: []string{"CLOUD_NAT_IP"},
	}
	// VPC_CONNECTOR resolves; CLOUD_NAT_IP and REDIS_HOST are required but absent.
	got := RequiredKeyViolations(res, []string{"VPC_CONNECTOR", "CLOUD_NAT_IP", "REDIS_HOST"})
	if len(got) != 2 || got[0] != "CLOUD_NAT_IP" || got[1] != "REDIS_HOST" {
		t.Errorf("violations = %v, want [CLOUD_NAT_IP REDIS_HOST]", got)
	}
	if len(RequiredKeyViolations(res, []string{"VPC_CONNECTOR"})) != 0 {
		t.Error("fully-resolved required set must pass the gate")
	}
}

func TestWellKnownValueSources_NonEmpty(t *testing.T) {
	if len(WellKnownValueSources()) == 0 {
		t.Error("catalog must not be empty")
	}
}

func TestWellKnownValueSources_ResolvesAtlasURI(t *testing.T) {
	entities := []Entity{
		{ID: "prod:atlas_cluster:menu", TypeID: "atlas_cluster", Name: "menu",
			Metadata: json.RawMessage(`{"connection_string":"mongodb+srv://menu.abcd.mongodb.net"}`)},
	}
	r := ResolveValues(WellKnownValueSources(), entities)
	if r.Resolved["ATLAS_URI"] != "mongodb+srv://menu.abcd.mongodb.net" {
		t.Errorf("ATLAS_URI = %q, want the atlas connection_string", r.Resolved["ATLAS_URI"])
	}
}
