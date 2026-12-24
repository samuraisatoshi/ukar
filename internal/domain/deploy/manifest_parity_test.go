package deploy

import "testing"

func TestCheckKeyParity_MissingKeyInOneEnv(t *testing.T) {
	ms := []Manifest{
		{Service: "api", Env: "dev", EnvVars: []EnvVar{{Key: "FOO"}, {Key: "VPC_CONNECTOR"}}},
		{Service: "api", Env: "prod", EnvVars: []EnvVar{{Key: "FOO"}, {Key: "VPC_CONNECTOR"}}},
		{Service: "api", Env: "qa", EnvVars: []EnvVar{{Key: "FOO"}}}, // falta VPC_CONNECTOR
	}
	rep := CheckKeyParity(ms)
	if rep.Ok {
		t.Fatal("expected parity violation (qa sem VPC_CONNECTOR)")
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("want 1 violation, got %d: %+v", len(rep.Violations), rep.Violations)
	}
	v := rep.Violations[0]
	if v.Service != "api" || v.Env != "qa" {
		t.Errorf("violation should be api/qa, got %s/%s", v.Service, v.Env)
	}
	if len(v.MissingKeys) != 1 || v.MissingKeys[0] != "VPC_CONNECTOR" {
		t.Errorf("missing keys = %v, want [VPC_CONNECTOR]", v.MissingKeys)
	}
}

func TestCheckKeyParity_AllConsistent(t *testing.T) {
	ms := []Manifest{
		{Service: "api", Env: "dev", EnvVars: []EnvVar{{Key: "FOO"}, {Key: "BAR"}}},
		{Service: "api", Env: "qa", EnvVars: []EnvVar{{Key: "BAR"}, {Key: "FOO"}}},
	}
	if rep := CheckKeyParity(ms); !rep.Ok {
		t.Errorf("consistent key sets must pass, got %+v", rep.Violations)
	}
}

func TestCheckKeyParity_SingleEnvSkipped(t *testing.T) {
	ms := []Manifest{
		{Service: "solo", Env: "dev", EnvVars: []EnvVar{{Key: "ONLY"}}},
	}
	if rep := CheckKeyParity(ms); !rep.Ok {
		t.Errorf("single-env service has no peer; must not violate, got %+v", rep.Violations)
	}
}

// TestCheckKeyParity_ParamsExemptFromParity documents the design invariant:
// ParamRef values are read live from an externally-versioned resource (e.g.
// GCP Parameter Manager) and are expected to diverge across envs and over
// time via rollback — that is not drift. CheckKeyParity must keep comparing
// EnvVars only; a service that differs ONLY in Params must never violate.
func TestCheckKeyParity_ParamsExemptFromParity(t *testing.T) {
	ms := []Manifest{
		{Service: "api", Env: "dev", EnvVars: []EnvVar{{Key: "FOO"}},
			Params: []ParamRef{{Key: "llm_model_name", Reference: "projects/p/parameters/llm-model-name"}}},
		{Service: "api", Env: "prod", EnvVars: []EnvVar{{Key: "FOO"}},
			Params: []ParamRef{{Key: "rpm", Reference: "projects/p/parameters/rpm"}}}, // different Params entirely
	}
	if rep := CheckKeyParity(ms); !rep.Ok {
		t.Errorf("Params divergence must never trigger a key-parity violation, got %+v", rep.Violations)
	}
}

func TestCheckKeyParity_MultiServiceIndependent(t *testing.T) {
	ms := []Manifest{
		{Service: "a", Env: "dev", EnvVars: []EnvVar{{Key: "X"}}},
		{Service: "a", Env: "qa", EnvVars: []EnvVar{{Key: "X"}}},
		{Service: "b", Env: "dev", EnvVars: []EnvVar{{Key: "Y"}, {Key: "Z"}}},
		{Service: "b", Env: "qa", EnvVars: []EnvVar{{Key: "Y"}}}, // falta Z
	}
	rep := CheckKeyParity(ms)
	if rep.Ok || len(rep.Violations) != 1 || rep.Violations[0].Service != "b" {
		t.Errorf("expected exactly service b/qa violation, got %+v", rep.Violations)
	}
}
