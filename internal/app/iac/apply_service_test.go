package iacapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// newApplySvc wires an ApplyService with fresh in-memory fakes.
func newApplySvc() (*ApplyService, *fakeDomainRepo, *fakeDriftRepo) {
	domains := newFakeDomainRepo()
	drifts := newFakeDriftRepo()
	svc := NewApplyService(ApplyPorts{
		Domains: domains,
		Drifts:  drifts,
	}, newTestClock())
	return svc, domains, drifts
}

// seedApplyDomain saves a domain with the given status directly in the repo.
func seedApplyDomain(repo *fakeDomainRepo, name string, status iac.DomainStatus) {
	d := iac.IaCDomain{Name: name, Status: status}
	_ = repo.Save(context.Background(), d)
}

// ---------------------------------------------------------------------------
// Apply — valid transitions
// ---------------------------------------------------------------------------

func TestApplyFromPlanned(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusPlanned)

	if err := svc.Apply(ctx, "infra"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusApplied {
		t.Errorf("want applied, got %q", d.Status)
	}
}

func TestApplyFromDrifted(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusDrifted)

	if err := svc.Apply(ctx, "infra"); err != nil {
		t.Fatalf("apply from drifted: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusApplied {
		t.Errorf("want applied, got %q", d.Status)
	}
}

func TestApplyFromFailed(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusFailed)

	if err := svc.Apply(ctx, "infra"); err != nil {
		t.Fatalf("apply from failed: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusApplied {
		t.Errorf("want applied, got %q", d.Status)
	}
}

// Re-apply from applied is idempotent (applied → applied is in the FSM).
func TestApplyIdempotent(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusApplied)

	if err := svc.Apply(ctx, "infra"); err != nil {
		t.Fatalf("re-apply: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusApplied {
		t.Errorf("want applied, got %q", d.Status)
	}
}

// ---------------------------------------------------------------------------
// Apply — invalid transition
// ---------------------------------------------------------------------------

func TestApplyInvalidTransition(t *testing.T) {
	// There is no valid transition from applied → failed; Apply always goes to
	// applied. Test an indirect invalid case: no status allows
	// planned → drifted which means any invalid transition surfaces as
	// ErrInvalidTransition. We verify the sentinel by placing domain in a status
	// that has no path to applied... actually, all statuses can reach applied
	// per the FSM. To force an invalid transition path via Apply, we need a
	// domain whose status can't reach applied. There are none in the table.
	//
	// Instead, we verify Fail from a status that can't transition to failed.
	// planned → failed IS valid; applied → failed IS NOT valid.
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	// We test ErrInvalidTransition through Fail, since Apply always targets
	// applied and every status can reach applied in this FSM.
	seedApplyDomain(domains, "infra", iac.DomainStatusApplied)
	if err := svc.Fail(ctx, "infra"); !errors.Is(err, iac.ErrInvalidTransition) {
		t.Errorf("Fail from applied: want ErrInvalidTransition, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Apply — domain not found
// ---------------------------------------------------------------------------

func TestApplyNotFound(t *testing.T) {
	svc, _, _ := newApplySvc()
	ctx := context.Background()

	if err := svc.Apply(ctx, "ghost"); !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Fail — valid transitions
// ---------------------------------------------------------------------------

func TestFailFromPlanned(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusPlanned)

	if err := svc.Fail(ctx, "infra"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusFailed {
		t.Errorf("want failed, got %q", d.Status)
	}
}

func TestFailFromDrifted(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusDrifted)

	if err := svc.Fail(ctx, "infra"); err != nil {
		t.Fatalf("fail from drifted: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusFailed {
		t.Errorf("want failed, got %q", d.Status)
	}
}

// ---------------------------------------------------------------------------
// MarkDrifted — report not clean → transition applied → drifted
// ---------------------------------------------------------------------------

func TestMarkDriftedWhenNotClean(t *testing.T) {
	svc, domains, drifts := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusApplied)

	// Persist a non-clean drift report.
	_ = drifts.Save(ctx, "infra", iac.DriftReport{
		Drifts: []iac.Drift{
			{Domain: "infra", Resource: "db", Kind: iac.DriftKindChanged, Field: "region", Want: "a", Got: "b"},
		},
	})

	if err := svc.MarkDrifted(ctx, "infra"); err != nil {
		t.Fatalf("mark drifted: %v", err)
	}
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusDrifted {
		t.Errorf("want drifted, got %q", d.Status)
	}
}

// ---------------------------------------------------------------------------
// MarkDrifted — report clean → no-op
// ---------------------------------------------------------------------------

func TestMarkDriftedWhenClean(t *testing.T) {
	svc, domains, drifts := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusApplied)

	// Persist a clean (empty) drift report.
	_ = drifts.Save(ctx, "infra", iac.DriftReport{})

	if err := svc.MarkDrifted(ctx, "infra"); err != nil {
		t.Fatalf("mark drifted (clean): %v", err)
	}
	// Status must remain applied.
	d, _ := domains.Get(ctx, "infra")
	if d.Status != iac.DomainStatusApplied {
		t.Errorf("want applied (no-op), got %q", d.Status)
	}
}

// ---------------------------------------------------------------------------
// MarkDrifted — no drift report (ErrNotFound propagates)
// ---------------------------------------------------------------------------

func TestMarkDriftedNoReport(t *testing.T) {
	svc, domains, _ := newApplySvc()
	ctx := context.Background()

	seedApplyDomain(domains, "infra", iac.DomainStatusApplied)
	// No drift report saved → Latest returns ErrNotFound.

	if err := svc.MarkDrifted(ctx, "infra"); !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound (no drift report), got %v", err)
	}
}
