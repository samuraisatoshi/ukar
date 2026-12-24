package deploy

import (
	"reflect"
	"testing"
)

func TestRuntimeNaming_Resolve(t *testing.T) {
	coreAPI := map[string]string{"core-api": "acme-api-backend"}
	cases := []struct {
		name      string
		prefix    string
		overrides map[string]string
		m         Manifest
		want      string
	}{
		{"prefix only", "acme-api-", nil, Manifest{Service: "email-sender-go"}, "acme-api-email-sender-go"},
		{"override only", "", coreAPI, Manifest{Service: "core-api"}, "acme-api-backend"},
		{"override beats prefix", "acme-api-", coreAPI, Manifest{Service: "core-api"}, "acme-api-backend"},
		{"override of another service is ignored", "acme-api-", coreAPI, Manifest{Service: "worker"}, "acme-api-worker"},
		{"manifest runtime_name only", "", nil, Manifest{Service: "api", RuntimeName: "custom-api"}, "custom-api"},
		{"manifest runtime_name beats prefix", "acme-api-", nil, Manifest{Service: "api", RuntimeName: "custom-api"}, "custom-api"},
		{"manifest runtime_name beats override", "acme-api-", coreAPI, Manifest{Service: "core-api", RuntimeName: "custom-api"}, "custom-api"},
		{"empty override value is ignored", "p-", map[string]string{"api": ""}, Manifest{Service: "api"}, "p-api"},
		{"none: logical name", "", nil, Manifest{Service: "api"}, "api"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NewRuntimeNaming(tc.prefix, tc.overrides).Resolve(tc.m); got != tc.want {
				t.Fatalf("Resolve = %q, want %q", got, tc.want)
			}
		})
	}
}

// acme-api shape, built from the real workspace env strings.
func TestRuntimeNaming_AcmeApiRegression(t *testing.T) {
	n := NewRuntimeNaming("acme-api-", ParseRuntimeOverrides("core-api=acme-api-backend"))
	if got := n.Resolve(Manifest{Service: "core-api"}); got != "acme-api-backend" {
		t.Errorf("core-api resolves to %q, want acme-api-backend", got)
	}
	if got := n.Resolve(Manifest{Service: "email-sender-go"}); got != "acme-api-email-sender-go" {
		t.Errorf("email-sender-go resolves to %q, want acme-api-email-sender-go", got)
	}
}

func TestRuntimeNaming_CopiesOverrides(t *testing.T) {
	ov := map[string]string{"api": "first"}
	n := NewRuntimeNaming("", ov)
	ov["api"] = "mutated"
	if got := n.Resolve(Manifest{Service: "api"}); got != "first" {
		t.Fatalf("RuntimeNaming must copy its overrides, got %q", got)
	}
}

func TestParseRuntimeOverrides(t *testing.T) {
	cases := []struct {
		name string
		spec string
		want map[string]string
	}{
		{"empty", "", map[string]string{}},
		{"one pair", "core-api=acme-api-backend", map[string]string{"core-api": "acme-api-backend"}},
		{"two pairs with spaces", " a=b , c=d ", map[string]string{"a": "b", "c": "d"}},
		{"missing value ignored", "a=", map[string]string{}},
		{"missing key ignored", "=b", map[string]string{}},
		{"no equals ignored", "noequals", map[string]string{}},
		{"value keeps later equals", "a=b=c", map[string]string{"a": "b=c"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseRuntimeOverrides(tc.spec); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseRuntimeOverrides(%q) = %v, want %v", tc.spec, got, tc.want)
			}
		})
	}
}
