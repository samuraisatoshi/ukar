package icgapp

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestEmbeddedTBoxParses(t *testing.T) {
	tb, err := ParseTBox(ontology.TBoxYAML)
	if err != nil {
		t.Fatalf("embedded tbox: %v", err)
	}
	if len(tb.Hash) != 64 || tb.Hash != defaultTBox.Hash {
		t.Fatalf("hash %q must be the SHA-256 hex of the file", tb.Hash)
	}
	for _, id := range []string{"cloud_sql_instance", "firebase_rtdb", "firebase_storage", "firestore_database", "redis", "bucket"} {
		if !tb.IsA(id, "datastore") {
			t.Errorf("type %q must be a datastore", id)
		}
	}
	for _, c := range []string{"datastore", "identity", "endpoint", "secret_store", "compute_workload", "network_boundary"} {
		if cls, ok := tb.Classes[c]; !ok || !cls.Abstract {
			t.Errorf("class %q must exist and be abstract", c)
		}
	}
	if tb.Severity["violation"] != "high" || tb.Severity["warning"] != "medium" {
		t.Errorf("severity map: got %v", tb.Severity)
	}
}

func TestParseTBoxRefusesBadFiles(t *testing.T) {
	for name, raw := range map[string]string{
		"unknown key":    "version: 1\nclasses: {a: {}}\nextra: 1\n",
		"unknown parent": "version: 1\nclasses: {a: {parent: b}}\n",
		"cycle":          "version: 1\nclasses: {a: {parent: b}, b: {parent: a}}\n",
	} {
		if _, err := ParseTBox([]byte(raw)); !errors.Is(err, icg.ErrTBoxInvalid) {
			t.Errorf("%s: want ErrTBoxInvalid, got %v", name, err)
		}
	}
}

// TestAppliesToWithoutClassIsTheOldCheck is the mutation check: with no for_class the match is the old inline for_type check.
func TestAppliesToWithoutClassIsTheOldCheck(t *testing.T) {
	old := func(s ruleSpec, typeID string) bool { return !(s.ForType != "" && typeID != s.ForType) }
	types := append(sortedTypeIDs(), "unmapped_type", "")
	for _, forType := range types {
		for _, typeID := range types {
			s := ruleSpec{ForType: forType}
			if s.appliesTo(typeID) != old(s, typeID) {
				t.Fatalf("for_type %q, type %q: the match changed", forType, typeID)
			}
		}
	}
}

func TestAppliesToWithClass(t *testing.T) {
	cases := []struct {
		spec   ruleSpec
		typeID string
		want   bool
	}{
		{ruleSpec{ForClass: "datastore"}, "cloud_sql_instance", true},
		{ruleSpec{ForClass: "datastore"}, "firebase_rtdb", true},
		{ruleSpec{ForClass: "datastore"}, "service", false},
		{ruleSpec{ForClass: "resource"}, "service", true},
		{ruleSpec{ForClass: "datastore"}, "unmapped_type", false},
		{ruleSpec{ForClass: "no_such_class"}, "redis", false},
		{ruleSpec{ForClass: "datastore", ForType: "redis"}, "redis", true},
		{ruleSpec{ForClass: "datastore", ForType: "redis"}, "bucket", false},
		{ruleSpec{ForClass: "identity", ForType: "redis"}, "redis", false},
	}
	for _, c := range cases {
		if got := c.spec.appliesTo(c.typeID); got != c.want {
			t.Errorf("%+v on %q = %v, want %v", c.spec, c.typeID, got, c.want)
		}
	}
}

func TestClassIntegrity(t *testing.T) {
	policy := func(rule string) icg.Policy { return icg.Policy{ID: "p", Rule: json.RawMessage(rule)} }
	kinds := func(p icg.Policy) []string {
		var out []string
		for _, f := range RuleIntegrity(p) {
			out = append(out, f.Kind)
		}
		return out
	}
	if k := kinds(policy(`{"for_class":"datastore","condition":"metadata.cmek != null"}`)); len(k) != 0 {
		t.Errorf("a sound for_class rule: got %v", k)
	}
	if k := kinds(policy(`{"for_class":"blob","condition":"metadata.cmek != null"}`)); len(k) != 1 || k[0] != KindUnknownClass {
		t.Errorf("unknown class: got %v", k)
	}
	if k := kinds(policy(`{"check":"schema_parity","for_class":"datastore","entity_types":["redis"],"reference_env":"prod"}`)); len(k) != 1 || k[0] != KindClassIgnored {
		t.Errorf("schema_parity ignores for_class: got %v", k)
	}
	got := unmappedTypes([]icg.Entity{
		{TypeID: "redis", Env: "dev"}, {TypeID: "x_type", Env: "dev"}, {TypeID: "x_type", Env: "dev"}, {TypeID: "x_type", Env: "prod"},
	})
	if len(got) != 2 || got[0].Kind != KindUnmappedType || got[0].TypeID != "x_type" {
		t.Errorf("unmapped types: got %+v", got)
	}
}

func sortedTypeIDs() []string {
	var out []string
	for id := range defaultTBox.Types {
		out = append(out, id)
	}
	return out
}
