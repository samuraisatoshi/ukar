//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupContractDB(t *testing.T) (context.Context, *postgres.PgContractRepository, *postgres.PgContractDependentRepository) {
	t.Helper()
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg16",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	return ctx, postgres.NewPgContractRepository(pool), postgres.NewPgContractDependentRepository(pool)
}

// TestContracts0112_MigrationUpDownUpIdempotency mirrors the pattern already
// used across this package (e.g. TestAgentProfileRepo_MigrationIdempotency).
func TestContracts0112_MigrationUpDownUpIdempotency(t *testing.T) {
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg16",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (first up): %v", err)
	}
	if err := postgres.RunMigrationsDown(dsn); err != nil {
		t.Fatalf("RunMigrationsDown: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations (second up): %v", err)
	}
	t.Log("0112_contracts up->down->up idempotency: PASS")
}

// TestContractRepo_SaveWithVersionIdempotentAndHistory covers CD-CONTRACT-A3's
// core invariants: SaveWithVersion recording the same version twice is a
// no-op (idempotency), and N real changes produce N+1 rows in
// contract_versions (full audit history).
func TestContractRepo_SaveWithVersionIdempotentAndHistory(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, err := domain.NewContract("contracts/test/foo.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/foo.md", "hash1", now)
	if err != nil {
		t.Fatalf("NewContract: %v", err)
	}
	initialEntry := domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, CreatedAt: now}
	if err := repo.SaveWithVersion(ctx, c, initialEntry); err != nil {
		t.Fatalf("SaveWithVersion (initial): %v", err)
	}
	// Recording the exact same version+hash again must be a no-op.
	if err := repo.SaveWithVersion(ctx, c, initialEntry); err != nil {
		t.Fatalf("SaveWithVersion (duplicate): %v", err)
	}

	versions, err := repo.ListVersions(ctx, c.ID)
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions = %d, want 1 (duplicate record must be a no-op)", len(versions))
	}

	// 3 real changes -> 3 additional history rows (4 total including the initial).
	for i, sev := range []domain.BumpSeverity{domain.BumpMinor, domain.BumpMinor, domain.BumpMajor} {
		later := now.Add(time.Duration(i+1) * time.Hour)
		if err := c.Bump(sev, fmt.Sprintf("hash%d", i+2), later); err != nil {
			t.Fatalf("Bump %d: %v", i, err)
		}
		entry := domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, Breaking: sev == domain.BumpMajor, CreatedAt: later}
		if err := repo.SaveWithVersion(ctx, c, entry); err != nil {
			t.Fatalf("SaveWithVersion %d: %v", i, err)
		}
	}

	versions, err = repo.ListVersions(ctx, c.ID)
	if err != nil {
		t.Fatalf("ListVersions (after 3 bumps): %v", err)
	}
	if len(versions) != 4 {
		t.Fatalf("versions = %d, want 4 (1 initial + 3 bumps)", len(versions))
	}
	if !versions[3].Breaking {
		t.Fatalf("last version Breaking = false, want true (major bump)")
	}

	got, err := repo.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Version != c.Version {
		t.Fatalf("Get().Version = %v, want %v", got.Version, c.Version)
	}
}

// TestContractRepo_RecordVersionHashMismatchRejected covers the review fix:
// reusing a version number with a DIFFERENT content_hash must error, not
// silently discard the divergence.
func TestContractRepo_RecordVersionHashMismatchRejected(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, _ := domain.NewContract("contracts/test/mismatch.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/mismatch.md", "hash1", now)
	entry := domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: "hash1", CreatedAt: now}
	if err := repo.SaveWithVersion(ctx, c, entry); err != nil {
		t.Fatalf("SaveWithVersion (initial): %v", err)
	}

	conflicting := domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: "different-hash", CreatedAt: now}
	err := repo.RecordVersion(ctx, conflicting)
	if !errors.Is(err, domain.ErrVersionHashMismatch) {
		t.Fatalf("error = %v, want ErrVersionHashMismatch", err)
	}
}

// TestContractRepo_SaveRejectsVersionRegression covers the review fix: Save
// (and SaveWithVersion) must reject an update whose version is lower than
// what is already stored, not silently overwrite it (lost-update guard).
func TestContractRepo_SaveRejectsVersionRegression(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, _ := domain.NewContract("contracts/test/regress.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/regress.md", "hash1", now)
	if err := repo.SaveWithVersion(ctx, c, domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, CreatedAt: now}); err != nil {
		t.Fatalf("SaveWithVersion (initial): %v", err)
	}
	if err := c.Bump(domain.BumpMinor, "hash2", now.Add(time.Hour)); err != nil {
		t.Fatalf("Bump: %v", err)
	}
	if err := repo.SaveWithVersion(ctx, c, domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, CreatedAt: now.Add(time.Hour)}); err != nil {
		t.Fatalf("SaveWithVersion (bump): %v", err)
	}

	// Now try to write back the OLD (lower) version directly — simulates a
	// stale in-memory Contract from a concurrent reader.
	stale := domain.Contract{
		ID: c.ID, ContractType: c.ContractType, OwnerWorkspaceID: c.OwnerWorkspaceID,
		Version: domain.FirstSemVer, Status: c.Status, ContentHash: "hash1",
		VaultPath: c.VaultPath, CreatedAt: now, UpdatedAt: now,
	}
	err := repo.Save(ctx, stale)
	if !errors.Is(err, domain.ErrVersionRegression) {
		t.Fatalf("error = %v, want ErrVersionRegression", err)
	}

	got, err := repo.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Version != c.Version {
		t.Fatalf("current state regressed: Version = %v, want %v (the bumped version)", got.Version, c.Version)
	}
}

// TestContractRepo_SaveDoesNotTransferOwnership covers the review fix:
// owner_workspace_id must be immutable via Save, never silently overwritten.
func TestContractRepo_SaveDoesNotTransferOwnership(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, _ := domain.NewContract("contracts/test/owner.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/owner.md", "hash1", now)
	if err := repo.SaveWithVersion(ctx, c, domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, CreatedAt: now}); err != nil {
		t.Fatalf("SaveWithVersion (initial): %v", err)
	}

	hijack := c
	hijack.OwnerWorkspaceID = "OTHER-WORKSPACE"
	hijack.Version, _ = c.Version.Bump(domain.BumpPatch)
	if err := repo.Save(ctx, hijack); err != nil {
		t.Fatalf("Save (attempted ownership change): %v", err)
	}

	got, err := repo.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.OwnerWorkspaceID != "acme-api" {
		t.Fatalf("OwnerWorkspaceID = %q, want acme-api (Save must not transfer ownership)", got.OwnerWorkspaceID)
	}
}

func TestContractRepo_GetNotFound(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)
	_, err := repo.Get(ctx, "contracts/test/does-not-exist.md")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

func TestContractRepo_ListByOwnerAndType(t *testing.T) {
	ctx, repo, _ := setupContractDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	a, _ := domain.NewContract("contracts/test/list-a.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/list-a.md", "h1", now)
	b, _ := domain.NewContract("contracts/test/list-b.md", domain.ContractTypeEventSchema, "acme-api", "orders-api", "contracts/test/list-b.md", "h1", now)
	c, _ := domain.NewContract("contracts/test/list-c.md", domain.ContractTypeRESTAPI, "OTHER-OWNER", "other-domain", "contracts/test/list-c.md", "h1", now)
	for _, ct := range []domain.Contract{a, b, c} {
		if err := repo.SaveWithVersion(ctx, ct, domain.ContractVersionEntry{ContractID: ct.ID, Version: ct.Version, ContentHash: ct.ContentHash, CreatedAt: now}); err != nil {
			t.Fatalf("SaveWithVersion %s: %v", ct.ID, err)
		}
	}

	byOwner, err := repo.ListByOwner(ctx, "acme-api")
	if err != nil {
		t.Fatalf("ListByOwner: %v", err)
	}
	if len(byOwner) != 2 {
		t.Fatalf("ListByOwner(acme-api) = %d, want 2", len(byOwner))
	}

	byType, err := repo.ListByType(ctx, domain.ContractTypeRESTAPI)
	if err != nil {
		t.Fatalf("ListByType: %v", err)
	}
	if len(byType) != 2 {
		t.Fatalf("ListByType(rest-api) = %d, want 2", len(byType))
	}
}

func TestContractDependentRepo_AddIdempotentAndRemove(t *testing.T) {
	ctx, contractRepo, depRepo := setupContractDB(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, err := domain.NewContract("contracts/test/bar.md", domain.ContractTypeRESTAPI, "acme-api", "orders-api", "contracts/test/bar.md", "hash1", now)
	if err != nil {
		t.Fatalf("NewContract: %v", err)
	}
	if err := contractRepo.SaveWithVersion(ctx, c, domain.ContractVersionEntry{ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash, CreatedAt: now}); err != nil {
		t.Fatalf("SaveWithVersion contract: %v", err)
	}

	dep, err := domain.NewContractDependent(c.ID, c.OwnerWorkspaceID, c.OwnerDomain, "BACK-END", "consumer-domain", now)
	if err != nil {
		t.Fatalf("NewContractDependent: %v", err)
	}
	if err := depRepo.Add(ctx, dep); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := depRepo.Add(ctx, dep); err != nil {
		t.Fatalf("Add (duplicate): %v", err)
	}

	deps, err := depRepo.ListByContract(ctx, c.ID)
	if err != nil {
		t.Fatalf("ListByContract: %v", err)
	}
	if len(deps) != 1 {
		t.Fatalf("dependents = %d, want 1 (duplicate add must be a no-op)", len(deps))
	}

	byDependent, err := depRepo.ListByDependent(ctx, "BACK-END")
	if err != nil {
		t.Fatalf("ListByDependent: %v", err)
	}
	if len(byDependent) != 1 {
		t.Fatalf("ListByDependent(BACK-END) = %d, want 1", len(byDependent))
	}

	if err := depRepo.Remove(ctx, c.ID, "BACK-END", "consumer-domain"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if err := depRepo.Remove(ctx, c.ID, "BACK-END", "consumer-domain"); err != nil { // idempotent
		t.Fatalf("Remove (duplicate): %v", err)
	}
	deps, err = depRepo.ListByContract(ctx, c.ID)
	if err != nil {
		t.Fatalf("ListByContract (after remove): %v", err)
	}
	if len(deps) != 0 {
		t.Fatalf("dependents after remove = %d, want 0", len(deps))
	}
}
