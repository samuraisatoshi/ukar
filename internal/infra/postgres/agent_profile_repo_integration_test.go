//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type fixedAgentClock struct{ t time.Time }

func (c fixedAgentClock) Now() time.Time { return c.t }

var agentClock = fixedAgentClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}

func setupAgentProfileDB(t *testing.T) (context.Context, *postgres.PgAgentProfileRepo) {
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

	return ctx, postgres.NewPgAgentProfileRepo(pool)
}

func TestAgentProfileRepo_MigrationIdempotency(t *testing.T) {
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
	t.Log("migration up→down→up idempotency: PASS")
}

func TestAgentProfileRepo_SaveAndFind(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	p := agentregistry.AgentProfile{
		ID:           "code-reviewer",
		DisplayName:  "Code Reviewer",
		Role:         agentregistry.RoleReviewer,
		SystemPrompt: "You review code.",
		ModelPrimary: "claude-sonnet-4-6",
		Capabilities: []string{"code-review", "security"},
		AllowedTools: []string{"read", "grep"},
		Status:       agentregistry.StatusActive,
		BuiltIn:      false,
		CreatedAt:    agentClock.Now(),
		UpdatedAt:    agentClock.Now(),
	}

	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.ID != p.ID {
		t.Errorf("ID mismatch: got %q want %q", got.ID, p.ID)
	}
	if got.Role != p.Role {
		t.Errorf("Role mismatch: got %q want %q", got.Role, p.Role)
	}
	if got.Status != p.Status {
		t.Errorf("Status mismatch: got %q want %q", got.Status, p.Status)
	}
}

// TestAgentProfileRepo_SaveConditional_CAS covers the optimistic-lock guard
// (CD-AGENTREGISTRY-UPDATE-FOLLOWUPS) against a real Postgres backend: a
// write with a stale expectedUpdatedAt must be rejected (false, nil) without
// touching the row, while a write with the current expectedUpdatedAt must
// succeed and persist.
func TestAgentProfileRepo_SaveConditional_CAS(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	p := agentregistry.AgentProfile{
		ID: "cas-agent", DisplayName: "CAS Agent", Role: agentregistry.RoleReviewer,
		SystemPrompt: "v1", ModelPrimary: "claude-sonnet-4-6",
		Status: agentregistry.StatusActive, BuiltIn: false,
		CreatedAt: agentClock.Now(), UpdatedAt: agentClock.Now(),
	}
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save (seed): %v", err)
	}

	// A concurrent writer lands first, advancing updated_at.
	concurrent := p
	concurrent.SystemPrompt = "v2 from concurrent writer"
	concurrent.UpdatedAt = agentClock.Now().Add(time.Second)
	if err := repo.Save(ctx, concurrent); err != nil {
		t.Fatalf("Save (concurrent): %v", err)
	}

	// This caller's write is based on the now-stale original UpdatedAt.
	stale := concurrent
	stale.SystemPrompt = "v3 from stale writer"
	stale.UpdatedAt = agentClock.Now().Add(2 * time.Second)
	ok, err := repo.SaveConditional(ctx, stale, p.UpdatedAt)
	if err != nil {
		t.Fatalf("SaveConditional (stale): %v", err)
	}
	if ok {
		t.Fatal("SaveConditional (stale) = true, want false")
	}

	got, err := repo.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.SystemPrompt != "v2 from concurrent writer" {
		t.Fatalf("SystemPrompt = %q, want the concurrent writer's value preserved", got.SystemPrompt)
	}

	// A write with the CURRENT expectedUpdatedAt must succeed.
	fresh := concurrent
	fresh.SystemPrompt = "v3 from a fresh read"
	fresh.UpdatedAt = agentClock.Now().Add(3 * time.Second)
	ok, err = repo.SaveConditional(ctx, fresh, got.UpdatedAt)
	if err != nil {
		t.Fatalf("SaveConditional (fresh): %v", err)
	}
	if !ok {
		t.Fatal("SaveConditional (fresh) = false, want true")
	}
	got, err = repo.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatalf("FindByID (after fresh write): %v", err)
	}
	if got.SystemPrompt != "v3 from a fresh read" {
		t.Fatalf("SystemPrompt = %q, want the fresh write applied", got.SystemPrompt)
	}
}

func TestAgentProfileRepo_SaveBuiltInProtected(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	p := agentregistry.AgentProfile{
		ID:           "release-manager",
		DisplayName:  "Release Manager",
		Role:         agentregistry.RoleOrchestrator,
		SystemPrompt: "Original prompt.",
		ModelPrimary: "claude-opus-4-8",
		Status:       agentregistry.StatusActive,
		BuiltIn:      true,
		CreatedAt:    agentClock.Now(),
		UpdatedAt:    agentClock.Now(),
	}
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save (initial): %v", err)
	}

	// Attempt to overwrite with built_in=false and different prompt.
	updated := p
	updated.SystemPrompt = "New prompt — should not persist."
	updated.BuiltIn = false
	updated.UpdatedAt = agentClock.Now()
	// Save returns nil (no rows affected when guard fires, but no error).
	_ = repo.Save(ctx, updated)

	got, err := repo.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if !got.BuiltIn {
		t.Error("built_in was overwritten — expected true")
	}
	if got.SystemPrompt != "Original prompt." {
		t.Errorf("system_prompt changed unexpectedly: %q", got.SystemPrompt)
	}
}

func TestAgentProfileRepo_FindByCapability(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	p := agentregistry.AgentProfile{
		ID:           "security-auditor",
		DisplayName:  "Security Auditor",
		Role:         agentregistry.RoleSecurityAuditor,
		Capabilities: []string{"security", "owasp"},
		Status:       agentregistry.StatusActive,
		CreatedAt:    agentClock.Now(),
		UpdatedAt:    agentClock.Now(),
	}
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	results, err := repo.FindByCapability(ctx, "security")
	if err != nil {
		t.Fatalf("FindByCapability: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one profile with capability 'security'")
	}
	if results[0].ID != p.ID {
		t.Errorf("ID mismatch: got %q want %q", results[0].ID, p.ID)
	}
}

func TestAgentProfileRepo_FullCycle(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	clock := fixedAgentClock{t: time.Now().UTC()}

	p := agentregistry.AgentProfile{
		ID:           "full-cycle-agent",
		DisplayName:  "Full Cycle Agent",
		Role:         agentregistry.RoleSpecialist,
		SystemPrompt: "Specialist prompt.",
		ModelPrimary: "claude-sonnet-4-6",
		Capabilities: []string{"testing"},
		Status:       agentregistry.StatusDraft,
		CreatedAt:    clock.Now(),
		UpdatedAt:    clock.Now(),
	}

	// register
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save (register): %v", err)
	}

	// find
	found, err := repo.FindByID(ctx, p.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}

	// update (activate)
	if err := found.Activate(clock); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if err := repo.Save(ctx, found); err != nil {
		t.Fatalf("Save (activate): %v", err)
	}

	// deactivate
	if err := found.Deactivate(clock); err != nil {
		t.Fatalf("Deactivate: %v", err)
	}
	if err := repo.Save(ctx, found); err != nil {
		t.Fatalf("Save (deactivate): %v", err)
	}

	// find by status
	inactives, err := repo.FindByStatus(ctx, agentregistry.StatusInactive)
	if err != nil {
		t.Fatalf("FindByStatus: %v", err)
	}
	found2 := false
	for _, pp := range inactives {
		if pp.ID == p.ID {
			found2 = true
			break
		}
	}
	if !found2 {
		t.Errorf("profile %q not found in inactive list", p.ID)
	}
	t.Log("full lifecycle cycle: PASS")
}

func TestAgentProfileRepo_ExistsAndDelete(t *testing.T) {
	ctx, repo := setupAgentProfileDB(t)

	p := agentregistry.AgentProfile{
		ID:        "to-delete",
		Role:      agentregistry.RoleTester,
		Status:    agentregistry.StatusDraft,
		CreatedAt: agentClock.Now(),
		UpdatedAt: agentClock.Now(),
	}
	if err := repo.Save(ctx, p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	exists, err := repo.Exists(ctx, p.ID)
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if !exists {
		t.Fatal("expected Exists=true after Save")
	}

	if err := repo.Delete(ctx, p.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	exists, err = repo.Exists(ctx, p.ID)
	if err != nil {
		t.Fatalf("Exists after delete: %v", err)
	}
	if exists {
		t.Fatal("expected Exists=false after Delete")
	}
}
