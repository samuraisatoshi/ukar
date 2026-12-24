package deploy

import (
	"errors"
	"testing"
)

func step(cmd string) CompiledStep {
	return CompiledStep{Command: cmd, Description: "d", TimeoutSec: 60}
}

func validPhases() []CompiledPhase {
	return []CompiledPhase{
		{Name: PhasePreflight, Steps: []CompiledStep{step("ukar-cli tool deploy.preflight --json '{}'")}},
		{Name: PhaseAPIs, Steps: []CompiledStep{step("gcloud services enable run.googleapis.com --project={{project}}")}},
		{Name: PhaseDeploy, Steps: []CompiledStep{step("gcloud run deploy acme-api-core-api --image=x --project={{project}}")}},
		{Name: PhaseVerify, Steps: []CompiledStep{step("gcloud run services describe acme-api-core-api --project={{project}}")}},
	}
}

func TestNewCompiledRunbook_Valid(t *testing.T) {
	c, err := NewCompiledRunbook("core-api", Env("dev"), "acme-api-backend", validPhases())
	if err != nil {
		t.Fatalf("valid runbook rejected: %v", err)
	}
	if c.ID() != "deploy-core-api-dev" {
		t.Fatalf("deterministic id mismatch: %s", c.ID())
	}
	// Defensive copy: mutating the input must not affect the aggregate.
	phases := validPhases()
	c2, _ := NewCompiledRunbook("core-api", Env("dev"), "acme-api-backend", phases)
	phases[0].Steps[0].Command = "mutated"
	if c2.Phases[0].Steps[0].Command == "mutated" {
		t.Fatal("aggregate must defensively copy steps")
	}
}

func TestNewCompiledRunbook_Invariants(t *testing.T) {
	cases := []struct {
		name    string
		service string
		env     Env
		runtime string
		phases  []CompiledPhase
	}{
		{"empty service", "", Env("dev"), "x", validPhases()},
		{"invalid env", "svc", Env(""), "x", validPhases()},
		{"empty runtime name", "svc", Env("dev"), " ", validPhases()},
		{"no phases", "svc", Env("dev"), "x", nil},
		{"unknown phase", "svc", Env("dev"), "x", []CompiledPhase{{Name: "chaos", Steps: []CompiledStep{step("x")}}}},
		{"out of order", "svc", Env("dev"), "x", []CompiledPhase{
			{Name: PhaseDeploy, Steps: []CompiledStep{step("a")}},
			{Name: PhaseAPIs, Steps: []CompiledStep{step("b")}},
		}},
		{"duplicate phase", "svc", Env("dev"), "x", []CompiledPhase{
			{Name: PhaseAPIs, Steps: []CompiledStep{step("a")}},
			{Name: PhaseAPIs, Steps: []CompiledStep{step("b")}},
		}},
		{"phase without steps", "svc", Env("dev"), "x", []CompiledPhase{{Name: PhaseAPIs}}},
		{"empty command", "svc", Env("dev"), "x", []CompiledPhase{{Name: PhaseAPIs, Steps: []CompiledStep{{Command: " ", TimeoutSec: 5}}}}},
		{"zero timeout", "svc", Env("dev"), "x", []CompiledPhase{{Name: PhaseAPIs, Steps: []CompiledStep{{Command: "x", TimeoutSec: 0}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewCompiledRunbook(tc.service, tc.env, tc.runtime, tc.phases); err == nil {
				t.Fatal("invariant violation must be rejected")
			}
		})
	}
}

// Secrets travel only as references: a step embedding secret-looking plaintext
// (the shared runbook.MaskSecrets detector) must be rejected at construction.
func TestNewCompiledRunbook_RejectsPlaintextSecret(t *testing.T) {
	phases := []CompiledPhase{{Name: PhaseDeploy, Steps: []CompiledStep{
		step("gcloud run deploy x --set-env-vars=API_KEY=sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"),
	}}}
	_, err := NewCompiledRunbook("svc", Env("dev"), "x", phases)
	if err == nil {
		t.Fatal("plaintext secret in a step must be rejected")
	}
	if !errors.Is(err, ErrCompiledRunbookInvalid) {
		t.Fatalf("want ErrCompiledRunbookInvalid, got %v", err)
	}
}

// The logical→physical name rule lives in exactly one place.
func TestResolveRuntimeName(t *testing.T) {
	if got := ResolveRuntimeName(Manifest{Service: "zip-extractor"}, "acme-api-"); got != "acme-api-zip-extractor" {
		t.Fatalf("prefix convention: got %q", got)
	}
	if got := ResolveRuntimeName(Manifest{Service: "core-api", RuntimeName: "acme-api-backend"}, "acme-api-"); got != "acme-api-backend" {
		t.Fatalf("override must win: got %q", got)
	}
	if got := ResolveRuntimeName(Manifest{Service: "svc"}, ""); got != "svc" {
		t.Fatalf("no prefix → logical name: got %q", got)
	}
}
