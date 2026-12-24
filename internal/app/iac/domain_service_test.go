package iacapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

func newDomainSvc() (*DomainService, *fakeDomainRepo) {
	repo := newFakeDomainRepo()
	svc := NewDomainService(DomainPorts{Domains: repo}, newTestClock())
	return svc, repo
}

func makeResource(name string, kind iac.ResourceKind, attrs map[string]string) iac.Resource {
	if attrs == nil {
		attrs = make(map[string]string)
	}
	return iac.Resource{Name: name, Kind: kind, Attrs: attrs}
}

// ---------------------------------------------------------------------------
// Init / List / Get
// ---------------------------------------------------------------------------

func TestDomainServiceInit(t *testing.T) {
	svc, repo := newDomainSvc()
	ctx := context.Background()

	d, err := svc.Init(ctx, "payments-db", nil, nil, "payments database domain", "team-payments", "domain registration")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if d.Name != "payments-db" {
		t.Errorf("got name %q, want payments-db", d.Name)
	}
	if d.Status != iac.DomainStatusPlanned {
		t.Errorf("got status %q, want planned", d.Status)
	}
	if _, err := repo.Get(ctx, "payments-db"); err != nil {
		t.Errorf("domain must be persisted: %v", err)
	}
}

func TestDomainServiceInitEmptyName(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()
	if _, err := svc.Init(ctx, "", nil, nil, "desc", "team-x", "justification"); !errors.Is(err, iac.ErrEmptyName) {
		t.Errorf("want ErrEmptyName, got %v", err)
	}
}

func TestDomainServiceListAndGet(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "alpha", nil, nil, "alpha domain", "team-x", "domain registration")
	_, _ = svc.Init(ctx, "beta", nil, nil, "beta domain", "team-x", "domain registration")

	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("want 2 domains, got %d", len(list))
	}

	got, err := svc.Get(ctx, "alpha")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "alpha" {
		t.Errorf("got name %q, want alpha", got.Name)
	}
}

func TestDomainServiceGetNotFound(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()
	if _, err := svc.Get(ctx, "ghost"); !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Plan — Add
// ---------------------------------------------------------------------------

func TestDomainServicePlanAdd(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	// Current: no resources. Desired: one resource → one Add.
	_, _ = svc.Init(ctx, "infra", nil, nil, "infra domain", "team-x", "domain registration")

	desired := iac.IaCDomain{
		Resources: []iac.Resource{makeResource("db", "gcp_cloudsql", nil)},
	}
	plan, err := svc.Plan(ctx, "infra", desired)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Adds) != 1 || plan.Adds[0].Name != "db" {
		t.Errorf("want 1 add 'db', got %v", plan.Adds)
	}
	if len(plan.Changes) != 0 || len(plan.Deletes) != 0 {
		t.Errorf("want no changes/deletes, got changes=%v deletes=%v", plan.Changes, plan.Deletes)
	}
}

// ---------------------------------------------------------------------------
// Plan — Delete
// ---------------------------------------------------------------------------

func TestDomainServicePlanDelete(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	// Current: one resource. Desired: none → one Delete.
	_, _ = svc.Init(ctx, "infra", nil, []iac.Resource{makeResource("db", "gcp_cloudsql", nil)},
		"infra domain", "team-x", "domain registration")

	plan, err := svc.Plan(ctx, "infra", iac.IaCDomain{})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Deletes) != 1 || plan.Deletes[0].Name != "db" {
		t.Errorf("want 1 delete 'db', got %v", plan.Deletes)
	}
	if len(plan.Adds) != 0 || len(plan.Changes) != 0 {
		t.Errorf("want no adds/changes, got adds=%v changes=%v", plan.Adds, plan.Changes)
	}
}

// ---------------------------------------------------------------------------
// Plan — Change
// ---------------------------------------------------------------------------

func TestDomainServicePlanChange(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	// Current: db with region=us-east1. Desired: same name, region=us-central1.
	cur := makeResource("db", "gcp_cloudsql", map[string]string{"region": "us-east1"})
	_, _ = svc.Init(ctx, "infra", nil, []iac.Resource{cur}, "infra domain", "team-x", "domain registration")

	des := makeResource("db", "gcp_cloudsql", map[string]string{"region": "us-central1"})
	plan, err := svc.Plan(ctx, "infra", iac.IaCDomain{Resources: []iac.Resource{des}})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Name != "db" {
		t.Errorf("want 1 change 'db', got %v", plan.Changes)
	}
	if len(plan.Adds) != 0 || len(plan.Deletes) != 0 {
		t.Errorf("want no adds/deletes, got adds=%v deletes=%v", plan.Adds, plan.Deletes)
	}
}

// ---------------------------------------------------------------------------
// Plan — no-op (same attrs)
// ---------------------------------------------------------------------------

func TestDomainServicePlanNoOp(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	r := makeResource("db", "gcp_cloudsql", map[string]string{"region": "us-central1"})
	_, _ = svc.Init(ctx, "infra", nil, []iac.Resource{r}, "infra domain", "team-x", "domain registration")

	plan, err := svc.Plan(ctx, "infra", iac.IaCDomain{Resources: []iac.Resource{r}})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Adds) != 0 || len(plan.Changes) != 0 || len(plan.Deletes) != 0 {
		t.Errorf("want empty plan, got adds=%v changes=%v deletes=%v", plan.Adds, plan.Changes, plan.Deletes)
	}
}

// ---------------------------------------------------------------------------
// Plan — missing domain returns ErrNotFound
// ---------------------------------------------------------------------------

func TestDomainServicePlanNotFound(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()
	if _, err := svc.Plan(ctx, "ghost", iac.IaCDomain{}); !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Plan — BillOfMaterials
// ---------------------------------------------------------------------------

func TestDomainServicePlanBOM(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	_, _ = svc.Init(ctx, "infra", nil, nil, "infra domain", "team-x", "domain registration")
	desired := iac.IaCDomain{
		Resources: []iac.Resource{
			makeResource("db", "gcp_cloudsql", nil),
			makeResource("run", "gcp_cloud_run", nil),
		},
	}
	plan, err := svc.Plan(ctx, "infra", desired)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	bom := plan.BillOfMaterials()
	if bom[iac.ResourceKind("gcp_cloudsql")] != 1 {
		t.Errorf("BOM gcp_cloudsql: want 1, got %d", bom[iac.ResourceKind("gcp_cloudsql")])
	}
	if bom[iac.ResourceKind("gcp_cloud_run")] != 1 {
		t.Errorf("BOM gcp_cloud_run: want 1, got %d", bom[iac.ResourceKind("gcp_cloud_run")])
	}
}

// ---------------------------------------------------------------------------
// DependencyOrder — happy path (linear chain)
// ---------------------------------------------------------------------------

func TestDomainServiceDependencyOrderLinear(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	// network → db → app (must come out in that order).
	_, _ = svc.Init(ctx, "network", nil, nil, "network domain", "team-x", "domain registration")
	_, _ = svc.Init(ctx, "db", []string{"network"}, nil, "db domain", "team-x", "domain registration")
	_, _ = svc.Init(ctx, "app", []string{"db"}, nil, "app domain", "team-x", "domain registration")

	order, err := svc.DependencyOrder(ctx)
	if err != nil {
		t.Fatalf("dependency order: %v", err)
	}
	if len(order) != 3 {
		t.Fatalf("want 3 in order, got %d: %v", len(order), order)
	}

	pos := make(map[string]int, len(order))
	for i, name := range order {
		pos[name] = i
	}
	if pos["network"] >= pos["db"] {
		t.Errorf("network must precede db: order=%v", order)
	}
	if pos["db"] >= pos["app"] {
		t.Errorf("db must precede app: order=%v", order)
	}
}

// ---------------------------------------------------------------------------
// DependencyOrder — cycle detection
// ---------------------------------------------------------------------------

func TestDomainServiceDependencyOrderCycle(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	// a depends on b, b depends on a → cycle.
	_, _ = svc.Init(ctx, "a", []string{"b"}, nil, "a domain", "team-x", "domain registration")
	_, _ = svc.Init(ctx, "b", []string{"a"}, nil, "b domain", "team-x", "domain registration")

	_, err := svc.DependencyOrder(ctx)
	if !errors.Is(err, iac.ErrDomainCycle) {
		t.Errorf("want ErrDomainCycle, got %v", err)
	}
}

func TestDomainServiceDependencyOrderNoDomains(t *testing.T) {
	svc, _ := newDomainSvc()
	ctx := context.Background()

	order, err := svc.DependencyOrder(ctx)
	if err != nil {
		t.Fatalf("empty order: %v", err)
	}
	if len(order) != 0 {
		t.Errorf("want empty order, got %v", order)
	}
}
