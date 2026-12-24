package deploy

// CD-DEPLOY-MANIFEST-RETIRE: the pure rules of the retire (reason, plan, masked copy).

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

func TestCleanRetireReason(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"empty", "", "", true},
		{"only spaces", " \t\n ", "", true},
		{"one character", "x", "x", false},
		{"trimmed", "  stale since March  ", "stale since March", false},
		{"500 bytes", strings.Repeat("a", 500), strings.Repeat("a", 500), false},
		{"501 bytes", strings.Repeat("a", 501), "", true},
		{"500 bytes after the trim", "  " + strings.Repeat("a", 500) + "  ", strings.Repeat("a", 500), false},
		// The limit counts bytes, like the graph: 250 two-byte letters pass, 251 do not.
		{"250 two-byte letters", strings.Repeat("é", 250), strings.Repeat("é", 250), false},
		{"251 two-byte letters", strings.Repeat("é", 251), "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CleanRetireReason(tc.in)
			if tc.wantErr {
				if !errors.Is(err, ErrRetireReasonRequired) {
					t.Fatalf("want ErrRetireReasonRequired, got %v", err)
				}
				if got != "" {
					t.Fatalf("want an empty reason with the error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMaxRetireReasonLengthIsTheGraphLimit(t *testing.T) {
	if MaxRetireReasonLength != 500 {
		t.Fatalf("MaxRetireReasonLength = %d, want 500 (the limit of the graph removal)", MaxRetireReasonLength)
	}
}

func retireManifest() Manifest {
	return Manifest{Service: "old-api", Env: EnvDev}
}

func TestPlanRetire_OrderOfTheSteps(t *testing.T) {
	plan, err := PlanRetire(retireManifest(), "  stale  ", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []RetireStep{RetireStepArchive, RetireStepDeleteManifest, RetireStepRemoveEntity, RetireStepAudit}
	if !reflect.DeepEqual(plan.Steps, want) {
		t.Fatalf("steps = %v, want %v", plan.Steps, want)
	}
	if plan.Service != "old-api" || plan.Env != EnvDev {
		t.Fatalf("plan names %s/%s, want old-api/dev", plan.Service, plan.Env)
	}
	if plan.Reason != "stale" {
		t.Fatalf("reason = %q, want the trimmed reason", plan.Reason)
	}
}

func TestPlanRetire_NoEntityHasNoRemoveEntityStep(t *testing.T) {
	plan, err := PlanRetire(retireManifest(), "stale", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []RetireStep{RetireStepArchive, RetireStepDeleteManifest, RetireStepAudit}
	if !reflect.DeepEqual(plan.Steps, want) {
		t.Fatalf("steps = %v, want %v", plan.Steps, want)
	}
}

func TestPlanRetire_TheManifestGoesBeforeTheEntityAndTheCopyGoesFirst(t *testing.T) {
	plan, err := PlanRetire(retireManifest(), "stale", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	idx := map[RetireStep]int{}
	for i, s := range plan.Steps {
		idx[s] = i
	}
	if idx[RetireStepArchive] != 0 {
		t.Fatalf("the copy must be the first step, steps = %v", plan.Steps)
	}
	if idx[RetireStepDeleteManifest] > idx[RetireStepRemoveEntity] {
		t.Fatalf("the manifest must go before the entity, steps = %v", plan.Steps)
	}
	if idx[RetireStepAudit] != len(plan.Steps)-1 {
		t.Fatalf("the audit entry must be the last step, steps = %v", plan.Steps)
	}
}

func TestPlanRetire_RefusesABadReason(t *testing.T) {
	for _, reason := range []string{"", "   ", strings.Repeat("a", 501)} {
		plan, err := PlanRetire(retireManifest(), reason, true)
		if !errors.Is(err, ErrRetireReasonRequired) {
			t.Fatalf("reason of %d bytes: want ErrRetireReasonRequired, got %v", len(reason), err)
		}
		if len(plan.Steps) != 0 {
			t.Fatalf("a refused plan must have no steps, got %v", plan.Steps)
		}
	}
}

func TestMaskedManifest_MasksSecretValuesAndLeavesTheOriginal(t *testing.T) {
	m := Manifest{Service: "old-api", Env: EnvDev, EnvVars: []EnvVar{
		{Key: "DB_PASS", Value: "db-pass:3", Secret: true},
		{Key: "EMPTY_SECRET", Value: "", Secret: true},
		{Key: "LOG_LEVEL", Value: "debug"},
	}}
	got := MaskedManifest(m)
	if got.EnvVars[0].Value != shared.MaskedValue {
		t.Fatalf("secret value = %q, want the mask", got.EnvVars[0].Value)
	}
	if got.EnvVars[1].Value != shared.MaskedValue {
		t.Fatalf("empty secret value = %q, want the mask", got.EnvVars[1].Value)
	}
	if got.EnvVars[2].Value != "debug" {
		t.Fatalf("plain value = %q, want it unchanged", got.EnvVars[2].Value)
	}
	if m.EnvVars[0].Value != "db-pass:3" {
		t.Fatalf("the original lost its reference: %q", m.EnvVars[0].Value)
	}
	if got.Service != "old-api" || got.Env != EnvDev {
		t.Fatalf("the masked copy lost the identity: %s/%s", got.Service, got.Env)
	}
}

func TestMaskedManifest_NoEnvVars(t *testing.T) {
	m := Manifest{Service: "old-api", Env: EnvDev}
	if got := MaskedManifest(m); !reflect.DeepEqual(got, m) {
		t.Fatalf("a manifest with no env vars must stay as it is, got %+v", got)
	}
}
