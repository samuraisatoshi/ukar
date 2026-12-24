package runbookapp_test

import (
	"context"
	"testing"

	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

func TestBuiltinRunbooks_AreValid(t *testing.T) {
	rbs := runbookapp.BuiltinRunbooks("WS")
	if len(rbs) == 0 {
		t.Fatal("expected at least one builtin runbook")
	}
	for _, rb := range rbs {
		if err := rb.Validate(); err != nil {
			t.Errorf("builtin %q is invalid: %v", rb.ID, err)
		}
		if rb.WorkspaceID != "WS" {
			t.Errorf("builtin %q workspace = %q, want WS", rb.ID, rb.WorkspaceID)
		}
	}
}

func TestSeedBuiltins_Idempotent(t *testing.T) {
	fs := newFakeStore()
	svc := runbookapp.NewService(fs, fs)
	ctx := context.Background()
	if err := svc.SeedBuiltins(ctx, "WS"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := svc.SeedBuiltins(ctx, "WS"); err != nil {
		t.Fatalf("re-seed: %v", err)
	}
	rb, err := svc.Show(ctx, "WS", "ukar-core-redeploy")
	if err != nil {
		t.Fatalf("show seeded runbook: %v", err)
	}
	if rb.Version < 2 {
		t.Errorf("re-seed should bump version, got v%d", rb.Version)
	}
	if len(rb.Steps) != 3 || rb.Steps[0].Target != runbook.TargetLocal {
		t.Errorf("unexpected redeploy steps: %+v", rb.Steps)
	}
}
