//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

const iacWorkspace = "ws-iac-test"

// ---------------------------------------------------------------------------
// ConfigRepo
// ---------------------------------------------------------------------------

func TestPgIaCConfigRepo(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgIaCConfigRepo(pool, iacWorkspace)

	// ErrNotFound on missing key.
	_, err := repo.Get(ctx, "MISSING", iac.ConfigEnvDev)
	if !errors.Is(err, iac.ErrNotFound) {
		t.Fatalf("Get missing: want ErrNotFound, got %v", err)
	}

	// Upsert + Get round-trip.
	k1 := iac.ConfigKey{Name: "DB_URL", Env: iac.ConfigEnvDev, Value: "postgres://localhost/db", Secret: false}
	if err := repo.Upsert(ctx, k1); err != nil {
		t.Fatalf("Upsert k1: %v", err)
	}
	got, err := repo.Get(ctx, "DB_URL", iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("Get k1: %v", err)
	}
	iacAssertConfigKey(t, "after Upsert", k1, got)

	// Upsert is idempotent — same key, updated value and secret flag.
	k1v2 := iac.ConfigKey{Name: "DB_URL", Env: iac.ConfigEnvDev, Value: "postgres://localhost/db-v2", Secret: true}
	if err := repo.Upsert(ctx, k1v2); err != nil {
		t.Fatalf("Upsert k1v2: %v", err)
	}
	gotV2, err := repo.Get(ctx, "DB_URL", iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("Get k1v2: %v", err)
	}
	iacAssertConfigKey(t, "after upsert v2", k1v2, gotV2)

	// List by env includes both saved keys.
	k2 := iac.ConfigKey{Name: "API_KEY", Env: iac.ConfigEnvDev, Value: "key-dev", Secret: false}
	if err := repo.Upsert(ctx, k2); err != nil {
		t.Fatalf("Upsert k2: %v", err)
	}
	list, err := repo.List(ctx, iac.ConfigEnvDev)
	if err != nil {
		t.Fatalf("List dev: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("List dev: want >=2, got %d", len(list))
	}

	// List for a different env returns empty (not an error).
	listProd, err := repo.List(ctx, iac.ConfigEnvProd)
	if err != nil {
		t.Fatalf("List prod: %v", err)
	}
	if len(listProd) != 0 {
		t.Errorf("List prod: want 0 rows, got %d", len(listProd))
	}

	// Delete removes the key.
	if err := repo.Delete(ctx, "DB_URL", iac.ConfigEnvDev); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err = repo.Get(ctx, "DB_URL", iac.ConfigEnvDev)
	if !errors.Is(err, iac.ErrNotFound) {
		t.Fatalf("Get after Delete: want ErrNotFound, got %v", err)
	}

	// Deleting a non-existent key is a no-op.
	if err := repo.Delete(ctx, "PHANTOM", iac.ConfigEnvDev); err != nil {
		t.Fatalf("Delete non-existent: %v", err)
	}
}

// ---------------------------------------------------------------------------
// DomainRepo
// ---------------------------------------------------------------------------

func TestPgIaCDomainRepo(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgIaCDomainRepo(pool, iacWorkspace)

	// ErrNotFound on missing domain.
	_, err := repo.Get(ctx, "no-such-domain")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Fatalf("Get missing: want ErrNotFound, got %v", err)
	}

	// Build a domain with two resources and no deps.
	d1, err := iac.NewIaCDomain("payments-db", []string{}, []iac.Resource{
		{Kind: "gcp_sql_instance", Name: "db-main", Attrs: map[string]string{"region": "us-central1"}},
		{Kind: "gcp_sql_database", Name: "db-schema", Attrs: map[string]string{}},
	})
	if err != nil {
		t.Fatalf("NewIaCDomain: %v", err)
	}
	if err := repo.Save(ctx, d1); err != nil {
		t.Fatalf("Save d1: %v", err)
	}

	got, err := repo.Get(ctx, "payments-db")
	if err != nil {
		t.Fatalf("Get d1: %v", err)
	}
	iacAssertDomain(t, "after Save", d1, got)

	// Save is idempotent — update status and replace resources.
	d1v2 := d1
	d1v2.Status = iac.DomainStatusApplied
	d1v2.Resources = []iac.Resource{
		{Kind: "gcp_sql_instance", Name: "db-main", Attrs: map[string]string{"region": "eu-west1"}},
	}
	if err := repo.Save(ctx, d1v2); err != nil {
		t.Fatalf("Save d1v2: %v", err)
	}
	gotV2, err := repo.Get(ctx, "payments-db")
	if err != nil {
		t.Fatalf("Get d1v2: %v", err)
	}
	iacAssertDomain(t, "after upsert", d1v2, gotV2)
	if len(gotV2.Resources) != 1 {
		t.Errorf("resources after upsert: want 1, got %d", len(gotV2.Resources))
	}
	if gotV2.Resources[0].Attrs["region"] != "eu-west1" {
		t.Errorf("resource attr not updated: got %q", gotV2.Resources[0].Attrs["region"])
	}

	// Save a second domain with a depends_on reference.
	d2, err := iac.NewIaCDomain("api-service", []string{"payments-db"}, nil)
	if err != nil {
		t.Fatalf("NewIaCDomain d2: %v", err)
	}
	if err := repo.Save(ctx, d2); err != nil {
		t.Fatalf("Save d2: %v", err)
	}

	gotD2, err := repo.Get(ctx, "api-service")
	if err != nil {
		t.Fatalf("Get d2: %v", err)
	}
	if len(gotD2.DependsOn) != 1 || gotD2.DependsOn[0] != "payments-db" {
		t.Errorf("DependsOn not persisted: %+v", gotD2.DependsOn)
	}

	// List returns both domains.
	list, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) < 2 {
		t.Fatalf("List: want >=2, got %d", len(list))
	}
}

// ---------------------------------------------------------------------------
// DriftRepo
// ---------------------------------------------------------------------------

func TestPgIaCDriftRepo(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	driftRepo := postgres.NewPgIaCDriftRepo(pool, iacWorkspace)

	// Latest on empty domain → ErrNotFound.
	_, err := driftRepo.Latest(ctx, "drift-domain")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Fatalf("Latest empty: want ErrNotFound, got %v", err)
	}

	// Save a report with two drifts.
	report1 := iac.DriftReport{Drifts: []iac.Drift{
		{Domain: "drift-domain", Resource: "db-main", Kind: iac.DriftKindChanged, Field: "size", Want: "10GB", Got: "5GB"},
		{Domain: "drift-domain", Resource: "db-main", Kind: iac.DriftKindAdded, Field: "replica", Want: "", Got: "us-east1"},
	}}
	if err := driftRepo.Save(ctx, "drift-domain", report1); err != nil {
		t.Fatalf("Save report1: %v", err)
	}

	// Latest returns the saved report.
	latest, err := driftRepo.Latest(ctx, "drift-domain")
	if err != nil {
		t.Fatalf("Latest after report1: %v", err)
	}
	if len(latest.Drifts) != 2 {
		t.Fatalf("Latest drifts: want 2, got %d", len(latest.Drifts))
	}
	if latest.Drifts[0].Kind != iac.DriftKindChanged {
		t.Errorf("drift[0].Kind: want changed, got %q", latest.Drifts[0].Kind)
	}

	// Sleep to ensure a later detected_at for the second report.
	time.Sleep(10 * time.Millisecond)

	// Save a newer single-drift report; Latest must now return it.
	report2 := iac.DriftReport{Drifts: []iac.Drift{
		{Domain: "drift-domain", Resource: "svc-a", Kind: iac.DriftKindRemoved, Field: "env", Want: "FOO=bar", Got: ""},
	}}
	if err := driftRepo.Save(ctx, "drift-domain", report2); err != nil {
		t.Fatalf("Save report2: %v", err)
	}
	latest2, err := driftRepo.Latest(ctx, "drift-domain")
	if err != nil {
		t.Fatalf("Latest after report2: %v", err)
	}
	if len(latest2.Drifts) != 1 {
		t.Fatalf("Latest after report2 drifts: want 1, got %d", len(latest2.Drifts))
	}
	if latest2.Drifts[0].Resource != "svc-a" {
		t.Errorf("Latest after report2 resource: want svc-a, got %q", latest2.Drifts[0].Resource)
	}

	// Save an empty report is a no-op — no error, Latest still returns report2.
	if err := driftRepo.Save(ctx, "drift-domain", iac.DriftReport{}); err != nil {
		t.Fatalf("Save empty report: %v", err)
	}
	latest3, err := driftRepo.Latest(ctx, "drift-domain")
	if err != nil {
		t.Fatalf("Latest after empty save: %v", err)
	}
	if len(latest3.Drifts) != 1 {
		t.Errorf("Latest after empty save drifts: want 1, got %d", len(latest3.Drifts))
	}
}

// ---------------------------------------------------------------------------
// Assertion helpers
// ---------------------------------------------------------------------------

func iacAssertConfigKey(t *testing.T, phase string, want, got iac.ConfigKey) {
	t.Helper()
	if got.Name != want.Name {
		t.Errorf("[%s] Name: want %q, got %q", phase, want.Name, got.Name)
	}
	if got.Env != want.Env {
		t.Errorf("[%s] Env: want %q, got %q", phase, want.Env, got.Env)
	}
	if got.Value != want.Value {
		t.Errorf("[%s] Value: want %q, got %q", phase, want.Value, got.Value)
	}
	if got.Secret != want.Secret {
		t.Errorf("[%s] Secret: want %v, got %v", phase, want.Secret, got.Secret)
	}
}

func iacAssertDomain(t *testing.T, phase string, want, got iac.IaCDomain) {
	t.Helper()
	if got.Name != want.Name {
		t.Errorf("[%s] Name: want %q, got %q", phase, want.Name, got.Name)
	}
	if got.Status != want.Status {
		t.Errorf("[%s] Status: want %q, got %q", phase, want.Status, got.Status)
	}
	if len(got.DependsOn) != len(want.DependsOn) {
		t.Errorf("[%s] DependsOn len: want %d, got %d", phase, len(want.DependsOn), len(got.DependsOn))
	}
	if len(got.Resources) != len(want.Resources) {
		t.Errorf("[%s] Resources len: want %d, got %d", phase, len(want.Resources), len(got.Resources))
	}
}
