package deploy

import (
	"errors"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Pipeline FSM truth-table
// ---------------------------------------------------------------------------

// TestCanTransitionTruthTable exercises the full pipeline transition matrix:
// every (from, to) pair across all statuses is checked against the expected
// allow/deny outcome.
func TestCanTransitionTruthTable(t *testing.T) {
	all := []PipelineStatus{
		PipelineStatusPending,
		PipelineStatusRunning,
		PipelineStatusPromoted,
		PipelineStatusRolledBack,
		PipelineStatusFailed,
		PipelineStatusCancelled,
	}

	allowed := map[PipelineStatus]map[PipelineStatus]bool{
		PipelineStatusPending:    {PipelineStatusRunning: true},
		PipelineStatusRunning:    {PipelineStatusPromoted: true, PipelineStatusFailed: true, PipelineStatusCancelled: true},
		PipelineStatusPromoted:   {PipelineStatusRolledBack: true},
		PipelineStatusFailed:     {PipelineStatusRunning: true},
		PipelineStatusRolledBack: {},
		PipelineStatusCancelled:  {},
	}

	for _, from := range all {
		for _, to := range all {
			want := allowed[from][to]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestCanTransitionRejectsInvalidStatus(t *testing.T) {
	if CanTransition("bogus", PipelineStatusRunning) {
		t.Error("expected invalid from-status to be rejected")
	}
	if CanTransition(PipelineStatusPending, "bogus") {
		t.Error("expected invalid to-status to be rejected")
	}
}

func TestAllowedFromIsCopy(t *testing.T) {
	got := AllowedFrom(PipelineStatusPending)
	if len(got) != 1 {
		t.Fatalf("expected 1 transition from pending, got %d", len(got))
	}
	got[0] = "mutated"
	if AllowedFrom(PipelineStatusPending)[0] == "mutated" {
		t.Error("AllowedFrom must return a defensive copy")
	}
}

func TestIsPipelineTerminal(t *testing.T) {
	if !IsPipelineTerminal(PipelineStatusRolledBack) {
		t.Error("rolled_back must be terminal")
	}
	if !IsPipelineTerminal(PipelineStatusCancelled) {
		t.Error("cancelled must be terminal")
	}
	if IsPipelineTerminal(PipelineStatusRunning) {
		t.Error("running must not be terminal")
	}
	if IsPipelineTerminal(PipelineStatusPending) {
		t.Error("pending must not be terminal")
	}
}

func TestPipelineApplyEventValidTransition(t *testing.T) {
	p, err := NewPipeline("pl-1", "my-svc", "v1.0.0", EnvDev)
	if err != nil {
		t.Fatalf("NewPipeline: %v", err)
	}

	ev := PipelineEvent{
		Status: PipelineStatusRunning,
		Stage:  StageDeploy,
		At:     time.Unix(1000, 0),
		Note:   "started",
	}
	if err := p.ApplyEvent(ev); err != nil {
		t.Fatalf("ApplyEvent(pending→running): %v", err)
	}
	if p.Status != PipelineStatusRunning {
		t.Errorf("expected status running, got %s", p.Status)
	}
	if len(p.History) != 1 {
		t.Errorf("expected history length 1, got %d", len(p.History))
	}
}

func TestPipelineApplyEventInvalidTransition(t *testing.T) {
	p, _ := NewPipeline("pl-2", "svc", "v1", EnvDev)
	// pending → promoted is not allowed
	ev := PipelineEvent{Status: PipelineStatusPromoted, Stage: StageDone}
	err := p.ApplyEvent(ev)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestPipelineRetryTransition(t *testing.T) {
	p, _ := NewPipeline("pl-3", "svc", "v1", EnvProd)

	// pending → running
	_ = p.ApplyEvent(PipelineEvent{Status: PipelineStatusRunning, Stage: StageDeploy})
	// running → failed
	_ = p.ApplyEvent(PipelineEvent{Status: PipelineStatusFailed, Stage: StageDeploy})
	// failed → running (retry)
	err := p.ApplyEvent(PipelineEvent{Status: PipelineStatusRunning, Stage: StageDeploy})
	if err != nil {
		t.Errorf("retry transition failed→running should be allowed: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Manifest.Validate
// ---------------------------------------------------------------------------

func TestManifestValidateClean(t *testing.T) {
	m, err := NewManifest("svc", EnvDev, "img:latest",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{MinInstances: 1, MaxInstances: 3}, false)
	if err != nil {
		t.Fatalf("NewManifest: %v", err)
	}
	if probs := m.Validate(); len(probs) != 0 {
		t.Errorf("expected no problems, got: %v", probs)
	}
}

func TestManifestValidateNonSecretEmptyValue(t *testing.T) {
	vars := []EnvVar{
		{Key: "PORT", Value: "8080", Secret: false},
		{Key: "DB_PASS", Value: "", Secret: false}, // invalid: non-secret without value
	}
	m, _ := NewManifest("svc", EnvStaging, "img:v2",
		nil, vars, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false)
	probs := m.Validate()
	if len(probs) == 0 {
		t.Error("expected at least one problem for non-secret env var without value")
	}
}

func TestManifestValidateSecretEmptyValueAllowed(t *testing.T) {
	vars := []EnvVar{
		{Key: "DB_PASS", Value: "", Secret: true}, // OK: secret reference
	}
	m, _ := NewManifest("svc", EnvProd, "img:v3",
		nil, vars, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false)
	if probs := m.Validate(); len(probs) != 0 {
		t.Errorf("secret env var with empty value should be valid, got: %v", probs)
	}
}

func TestManifestValidateIAMBindingMissingFields(t *testing.T) {
	bindings := []IAMBinding{
		{Member: "sa@proj.iam", Role: "roles/run.invoker"}, // valid
		{Member: "", Role: "roles/viewer"},                 // invalid: no member
		{Member: "sa@proj.iam", Role: ""},                  // invalid: no role
	}
	m, _ := NewManifest("svc", EnvDev, "img",
		nil, nil, nil, bindings, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false)
	probs := m.Validate()
	if len(probs) != 2 {
		t.Errorf("expected 2 IAM problems, got %d: %v", len(probs), probs)
	}
}

func TestManifestValidateParamMissingFields(t *testing.T) {
	m, _ := NewManifest("svc", EnvDev, "img",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false)
	m.Params = []ParamRef{
		{Key: "llm_model_name", Reference: "projects/p/locations/global/parameters/llm-model-name"}, // valid
		{Key: "", Reference: "projects/p/locations/global/parameters/rpm"},                          // invalid: no key
		{Key: "ttl", Reference: ""},                                                                 // invalid: no reference
	}
	probs := m.Validate()
	if len(probs) != 2 {
		t.Errorf("expected 2 param problems, got %d: %v", len(probs), probs)
	}
}

func TestManifestValidateWorkloadMaxLessThanMin(t *testing.T) {
	m, _ := NewManifest("svc", EnvProd, "img",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{MinInstances: 3, MaxInstances: 1}, false)
	probs := m.Validate()
	if len(probs) == 0 {
		t.Error("expected a problem when max_instances < min_instances")
	}
}

func TestNewManifestDefensiveCopy(t *testing.T) {
	original := []string{"sa@proj.iam"}
	m, _ := NewManifest("svc", EnvDev, "img",
		nil, nil, nil, nil, original, nil,
		NetworkSpec{}, WorkloadSpec{}, false)
	original[0] = "mutated"
	if m.ServiceAccounts[0] == "mutated" {
		t.Error("NewManifest must return a defensive copy of service accounts")
	}
}

func TestNewManifestValidation(t *testing.T) {
	if _, err := NewManifest("", EnvDev, "img",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false); !errors.Is(err, ErrEmptyService) {
		t.Errorf("want ErrEmptyService, got %v", err)
	}
	// shared.Env.Valid() deliberately accepts any non-empty, non-whitespace
	// string (workspaces may use custom envs like "hml" or "sandbox-xyz") —
	// only an empty/whitespace-only env is rejected. A non-empty-but-
	// non-canonical value like "invalid" is a legitimate custom env, not an
	// error.
	if _, err := NewManifest("svc", "   ", "img",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false); !errors.Is(err, ErrInvalidEnv) {
		t.Errorf("want ErrInvalidEnv for whitespace-only env, got %v", err)
	}
	if _, err := NewManifest("svc", "sandbox-xyz", "img",
		nil, nil, nil, nil, nil, nil,
		NetworkSpec{}, WorkloadSpec{}, false); err != nil {
		t.Errorf("custom non-canonical env must be accepted, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Gate.Blocks
// ---------------------------------------------------------------------------

func TestGateBlocks(t *testing.T) {
	g, _ := NewGate("pl-1", StageDeploy, "smoke-test")

	// Pending gate blocks.
	if !g.Blocks() {
		t.Error("pending gate must block")
	}

	// Failed gate blocks.
	g.Status = GateStatusFailed
	if !g.Blocks() {
		t.Error("failed gate must block")
	}

	// Passed gate does not block.
	g.Status = GateStatusPassed
	if g.Blocks() {
		t.Error("passed gate must not block")
	}

	// Skipped gate does not block.
	g.Status = GateStatusSkipped
	if g.Blocks() {
		t.Error("skipped gate must not block")
	}
}

func TestGateIsResolved(t *testing.T) {
	g, _ := NewGate("pl-1", StageVerify, "integration")
	if g.IsResolved() {
		t.Error("pending gate must not be resolved")
	}
	g.Status = GateStatusPassed
	if !g.IsResolved() {
		t.Error("passed gate must be resolved")
	}
}

func TestNewGateValidation(t *testing.T) {
	if _, err := NewGate("", StageDeploy, "gate"); !errors.Is(err, ErrEmptyService) {
		t.Errorf("want ErrEmptyService for empty pipeline, got %v", err)
	}
	if _, err := NewGate("pl-1", "bad-stage", "gate"); !errors.Is(err, ErrManifestInvalid) {
		t.Errorf("want ErrManifestInvalid for bad stage, got %v", err)
	}
	if _, err := NewGate("pl-1", StageDeploy, ""); !errors.Is(err, ErrManifestInvalid) {
		t.Errorf("want ErrManifestInvalid for empty name, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// RBACPolicy.Allows
// ---------------------------------------------------------------------------

func TestRBACPolicyAllows(t *testing.T) {
	p := NewRBACPolicy("agent", "my-svc", []string{"deploy", "promote"})

	if !p.Allows("my-svc", "deploy") {
		t.Error("expected Allows(my-svc, deploy) = true")
	}
	if !p.Allows("my-svc", "promote") {
		t.Error("expected Allows(my-svc, promote) = true")
	}
	if p.Allows("my-svc", "rollback") {
		t.Error("expected Allows(my-svc, rollback) = false")
	}
	if p.Allows("other-svc", "deploy") {
		t.Error("expected Allows(other-svc, deploy) = false (wrong resource)")
	}
}

func TestNewRBACPolicyDefensiveCopy(t *testing.T) {
	actions := []string{"deploy"}
	p := NewRBACPolicy("agent", "svc", actions)
	actions[0] = "mutated"
	if p.Actions[0] == "mutated" {
		t.Error("NewRBACPolicy must return a defensive copy of actions")
	}
}

func TestRBACPolicyAllowsEmptyActions(t *testing.T) {
	p := NewRBACPolicy("agent", "svc", nil)
	if p.Allows("svc", "deploy") {
		t.Error("policy with no actions must deny all")
	}
}
