package deploy

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateRuntimeName(t *testing.T) {
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"typical", "acme-api-backend", true},
		{"one letter", "a", true},
		{"letter and digit", "a1", true},
		{"63 characters", "a" + strings.Repeat("b", 62), true},
		{"flag-like", "--flags-file=x", false},
		{"starts with dash", "-a", false},
		{"ends with dash", "a-", false},
		{"uppercase", "Api", false},
		{"space", "a b", false},
		{"underscore", "a_b", false},
		{"dot", "a.b", false},
		{"starts with digit", "1abc", false},
		{"trailing newline", "abc\n", false},
		{"64 characters", "a" + strings.Repeat("b", 63), false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateRuntimeName(tc.in)
			if (err == nil) != tc.ok {
				t.Fatalf("ValidateRuntimeName(%q) = %v, want ok=%v", tc.in, err, tc.ok)
			}
			if err != nil && (!errors.Is(err, ErrInvalidRuntimeName) || !errors.Is(err, ErrManifestInvalid)) {
				t.Errorf("error must wrap ErrInvalidRuntimeName and ErrManifestInvalid: %v", err)
			}
		})
	}
}

// Source names the input that decides Resolve, in the same precedence.
func TestRuntimeNaming_SourceMatchesResolve(t *testing.T) {
	ov := map[string]string{"core-api": "acme-api-backend"}
	cases := []struct {
		name   string
		prefix string
		ov     map[string]string
		m      Manifest
		want   RuntimeNameSource
	}{
		{"manifest wins over all", "p-", ov, Manifest{Service: "core-api", RuntimeName: "x"}, RuntimeNameFromManifest},
		{"override wins over prefix", "p-", ov, Manifest{Service: "core-api"}, RuntimeNameFromOverride},
		{"prefix", "p-", ov, Manifest{Service: "worker"}, RuntimeNameFromPrefix},
		{"logical service name", "", nil, Manifest{Service: "worker"}, RuntimeNameFromService},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := NewRuntimeNaming(tc.prefix, tc.ov)
			if got := n.Source(tc.m); got != tc.want {
				t.Fatalf("Source = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRuntimeNaming_ResolveChecked(t *testing.T) {
	n := NewRuntimeNaming("acme-api-", ParseRuntimeOverrides("core-api=acme-api-backend"))
	if got, err := n.ResolveChecked(Manifest{Service: "core-api"}); err != nil || got != "acme-api-backend" {
		t.Fatalf("valid name: got %q, %v", got, err)
	}
	bad := []struct {
		name       string
		naming     RuntimeNaming
		m          Manifest
		wantSource string
	}{
		{"bad manifest runtime_name", n, Manifest{Service: "api", RuntimeName: "--flags-file=x"}, "manifest runtime_name"},
		{"bad override", NewRuntimeNaming("", ParseRuntimeOverrides("api=-bad")), Manifest{Service: "api"}, "runtime_name_overrides"},
		{"bad prefix", NewRuntimeNaming("Bad_", nil), Manifest{Service: "api"}, "runtime_prefix"},
		{"bad logical name", NewRuntimeNaming("", nil), Manifest{Service: "Core_API"}, "logical service name"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.naming.ResolveChecked(tc.m)
			if err == nil || got != "" {
				t.Fatalf("want an error and no name, got %q, %v", got, err)
			}
			if !errors.Is(err, ErrInvalidRuntimeName) || !strings.Contains(err.Error(), tc.wantSource) || !strings.Contains(err.Error(), tc.m.Service) {
				t.Fatalf("error must wrap ErrInvalidRuntimeName and name the service and %q: %v", tc.wantSource, err)
			}
		})
	}
}
