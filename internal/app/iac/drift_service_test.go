package iacapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// newDriftSvc wires a DriftService with a fresh fake domain repo, drift repo,
// and inspector. Pass nil for inspector to test the fail-fast path.
func newDriftSvc(inspector iac.Inspector) (*DriftService, *fakeDomainRepo, *fakeDriftRepo) {
	domains := newFakeDomainRepo()
	drifts := newFakeDriftRepo()
	svc := NewDriftService(DriftPorts{
		Domains:   domains,
		Inspector: inspector,
		Drifts:    drifts,
	}, newTestClock())
	return svc, domains, drifts
}

// seedDomain is a helper that saves a domain directly in the repo.
func seedDomain(repo *fakeDomainRepo, name string, status iac.DomainStatus, resources []iac.Resource) {
	d := iac.IaCDomain{Name: name, Status: status, Resources: resources}
	_ = repo.Save(context.Background(), d)
}

// ---------------------------------------------------------------------------
// Detect — nil Inspector (fail-fast)
// ---------------------------------------------------------------------------

func TestDriftDetectInspectorNil(t *testing.T) {
	svc, _, _ := newDriftSvc(nil)
	ctx := context.Background()

	_, err := svc.Detect(ctx, "infra")
	if !errors.Is(err, iac.ErrInspectorUnavailable) {
		t.Errorf("want ErrInspectorUnavailable, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Detect — domain not found
// ---------------------------------------------------------------------------

func TestDriftDetectDomainNotFound(t *testing.T) {
	inspector := newFakeInspector()
	svc, _, _ := newDriftSvc(inspector)
	ctx := context.Background()

	_, err := svc.Detect(ctx, "ghost")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Detect — Added (resource in observed, absent in desired)
// ---------------------------------------------------------------------------

func TestDriftDetectAdded(t *testing.T) {
	inspector := newFakeInspector()
	svc, domains, drifts := newDriftSvc(inspector)
	ctx := context.Background()

	// Desired: no resources. Observed: one extra resource → Added.
	seedDomain(domains, "infra", iac.DomainStatusApplied, nil)
	inspector.observed["infra"] = iac.IaCDomain{
		Name: "infra",
		Resources: []iac.Resource{
			{Name: "ghost-db", Kind: "gcp_cloudsql", Attrs: make(map[string]string)},
		},
	}

	report, err := svc.Detect(ctx, "infra")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(report.Drifts) != 1 {
		t.Fatalf("want 1 drift, got %d: %v", len(report.Drifts), report.Drifts)
	}
	d := report.Drifts[0]
	if d.Kind != iac.DriftKindAdded || d.Resource != "ghost-db" {
		t.Errorf("unexpected drift: %+v", d)
	}

	// Report must also be persisted.
	saved, err := drifts.Latest(ctx, "infra")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if len(saved.Drifts) != 1 {
		t.Error("persisted report must match returned report")
	}
}

// ---------------------------------------------------------------------------
// Detect — Removed (resource in desired, absent in observed)
// ---------------------------------------------------------------------------

func TestDriftDetectRemoved(t *testing.T) {
	inspector := newFakeInspector()
	svc, domains, _ := newDriftSvc(inspector)
	ctx := context.Background()

	// Desired: one resource. Observed: empty → Removed.
	seedDomain(domains, "infra", iac.DomainStatusApplied, []iac.Resource{
		{Name: "db", Kind: "gcp_cloudsql", Attrs: make(map[string]string)},
	})
	inspector.observed["infra"] = iac.IaCDomain{Name: "infra"}

	report, err := svc.Detect(ctx, "infra")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(report.Drifts) != 1 {
		t.Fatalf("want 1 drift, got %d: %v", len(report.Drifts), report.Drifts)
	}
	d := report.Drifts[0]
	if d.Kind != iac.DriftKindRemoved || d.Resource != "db" {
		t.Errorf("unexpected drift: %+v", d)
	}
}

// ---------------------------------------------------------------------------
// Detect — Changed (resource in both, attr value differs)
// ---------------------------------------------------------------------------

func TestDriftDetectChanged(t *testing.T) {
	inspector := newFakeInspector()
	svc, domains, _ := newDriftSvc(inspector)
	ctx := context.Background()

	// Desired: db with region=us-central1. Observed: db with region=us-east1.
	seedDomain(domains, "infra", iac.DomainStatusApplied, []iac.Resource{
		{Name: "db", Kind: "gcp_cloudsql", Attrs: map[string]string{"region": "us-central1"}},
	})
	inspector.observed["infra"] = iac.IaCDomain{
		Name: "infra",
		Resources: []iac.Resource{
			{Name: "db", Kind: "gcp_cloudsql", Attrs: map[string]string{"region": "us-east1"}},
		},
	}

	report, err := svc.Detect(ctx, "infra")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(report.Drifts) != 1 {
		t.Fatalf("want 1 drift, got %d: %v", len(report.Drifts), report.Drifts)
	}
	d := report.Drifts[0]
	if d.Kind != iac.DriftKindChanged {
		t.Errorf("want Changed, got %q", d.Kind)
	}
	if d.Field != "region" {
		t.Errorf("want Field=region, got %q", d.Field)
	}
	if d.Want != "us-central1" || d.Got != "us-east1" {
		t.Errorf("want Want=us-central1 Got=us-east1, got Want=%q Got=%q", d.Want, d.Got)
	}
}

// ---------------------------------------------------------------------------
// Detect — Clean (no drift)
// ---------------------------------------------------------------------------

func TestDriftDetectClean(t *testing.T) {
	inspector := newFakeInspector()
	svc, domains, _ := newDriftSvc(inspector)
	ctx := context.Background()

	attrs := map[string]string{"region": "us-central1"}
	seedDomain(domains, "infra", iac.DomainStatusApplied, []iac.Resource{
		{Name: "db", Kind: "gcp_cloudsql", Attrs: attrs},
	})
	inspector.observed["infra"] = iac.IaCDomain{
		Name: "infra",
		Resources: []iac.Resource{
			{Name: "db", Kind: "gcp_cloudsql", Attrs: map[string]string{"region": "us-central1"}},
		},
	}

	report, err := svc.Detect(ctx, "infra")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if !report.Clean() {
		t.Errorf("want clean report, got drifts: %v", report.Drifts)
	}
}

// ---------------------------------------------------------------------------
// Latest
// ---------------------------------------------------------------------------

func TestDriftLatestHappy(t *testing.T) {
	inspector := newFakeInspector()
	svc, domains, _ := newDriftSvc(inspector)
	ctx := context.Background()

	seedDomain(domains, "infra", iac.DomainStatusApplied, nil)
	inspector.observed["infra"] = iac.IaCDomain{
		Name: "infra",
		Resources: []iac.Resource{
			{Name: "extra", Kind: "gcp_cloudsql", Attrs: make(map[string]string)},
		},
	}

	// Detect populates the drift repo.
	_, err := svc.Detect(ctx, "infra")
	if err != nil {
		t.Fatalf("detect: %v", err)
	}

	report, err := svc.Latest(ctx, "infra")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if len(report.Drifts) != 1 {
		t.Errorf("want 1 drift in latest, got %d", len(report.Drifts))
	}
}

func TestDriftLatestNotFound(t *testing.T) {
	inspector := newFakeInspector()
	svc, _, _ := newDriftSvc(inspector)
	ctx := context.Background()

	_, err := svc.Latest(ctx, "never-detected")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
