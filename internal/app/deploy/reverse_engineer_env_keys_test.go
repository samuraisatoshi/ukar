package depapp_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-AUDIT-ENV-KEYS-SOURCE: manifest_env_keys comes from Manifest.EnvVars only.
// use_groups, params, flags and services add no key, because the gcloud renderer turns
// only EnvVars into env vars. Fakes live in reverse_engineer_runtime_name_test.go.
func TestReverseEngineer_Audit_ManifestEnvKeysFromEnvVarsOnly(t *testing.T) {
	base := deploy.Manifest{
		Service: "core-api",
		Env:     deploy.Env("dev"),
		EnvVars: []deploy.EnvVar{{Key: "A", Value: "1"}, {Key: "B", Secret: true}, {Key: ""}, {Key: "C"}},
	}
	rich := base
	rich.UseGroups = true
	rich.Params = []deploy.ParamRef{{Key: "P1", Reference: "projects/p/parameters/p1"}}
	rich.Flags = []deploy.Flag{{Name: "F1", Enabled: true}}
	rich.Services = []deploy.ServiceSpec{{Name: "group-one", Version: "1"}}

	cases := map[string]deploy.Manifest{
		"plain": base,
		"use_groups with params, flags and services": rich,
	}
	want := []string{"A", "B", "C"}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			live := rnRead
			live.EnvKeys = []string{"A", "B", "C", "ONLY_LIVE"}
			reader := &rnReader{results: map[string]rnResult{"core-api": {cfg: live}}}
			svc, _, _ := newRN([]deploy.Manifest{m}, reader, nil)
			report, err := svc.Audit(context.Background(), "p", "r", "dev")
			if err != nil {
				t.Fatal(err)
			}
			audit := report.Services[0]
			if !reflect.DeepEqual(audit.ManifestEnvKeys, want) {
				t.Fatalf("manifest_env_keys = %v, want %v (own EnvVars only, empty key skipped)", audit.ManifestEnvKeys, want)
			}
			onlyLive := 0
			for _, g := range audit.Gaps {
				if strings.Contains(g, "ONLY_LIVE") {
					onlyLive++
				}
				if strings.Contains(g, "P1") || strings.Contains(g, "F1") {
					t.Errorf("params and flags must not appear as env keys: %q", g)
				}
			}
			if onlyLive != 1 {
				t.Errorf("a live key absent from EnvVars must be one gap, got %d in %v", onlyLive, audit.Gaps)
			}
		})
	}
}
