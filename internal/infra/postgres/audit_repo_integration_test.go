//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func setupAuditDB(t *testing.T) (context.Context, *postgres.PgAgentProfileRepo, *postgres.PgAuditRepo, string) {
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

	return ctx, postgres.NewPgAgentProfileRepo(pool), postgres.NewPgAuditRepo(pool), dsn
}

func TestAuditRepo_AppendAndList(t *testing.T) {
	ctx, profileRepo, auditRepo, _ := setupAuditDB(t)

	// agent_audit_log.agent_id has an FK to agent_profiles(id) (migration
	// 0039) — the referenced profile must exist before Append (mirrors the
	// seeding TestAuditRepo_AgentDeletePreservesAudit already does).
	clk := fixedAgentClock{t: time.Now().UTC()}
	if err := profileRepo.Save(ctx, agentregistry.AgentProfile{
		ID: "test-agent", Role: agentregistry.RoleSpecialist, Status: agentregistry.StatusActive,
		CreatedAt: clk.Now(), UpdatedAt: clk.Now(),
	}); err != nil {
		t.Fatalf("seed agent profile: %v", err)
	}

	entry := agentregistry.AuditEntry{
		EventType:  "profile.created",
		AgentID:    "test-agent",
		Payload:    map[string]string{"action": "create", "user": "alice"},
		OccurredAt: time.Now().UTC(),
	}

	if err := auditRepo.Append(ctx, entry); err != nil {
		t.Fatalf("Append: %v", err)
	}

	results, err := auditRepo.ListByEvent(ctx, "profile.created", 10)
	if err != nil {
		t.Fatalf("ListByEvent: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one audit entry")
	}
	if results[0].EventType != "profile.created" {
		t.Errorf("event type mismatch: %q", results[0].EventType)
	}
}

func TestAuditRepo_PayloadMasking(t *testing.T) {
	ctx, profileRepo, auditRepo, _ := setupAuditDB(t)

	// See TestAuditRepo_AppendAndList — the FK to agent_profiles(id) requires
	// seeding the referenced profile first.
	clk := fixedAgentClock{t: time.Now().UTC()}
	if err := profileRepo.Save(ctx, agentregistry.AgentProfile{
		ID: "test-agent", Role: agentregistry.RoleSpecialist, Status: agentregistry.StatusActive,
		CreatedAt: clk.Now(), UpdatedAt: clk.Now(),
	}); err != nil {
		t.Fatalf("seed agent profile: %v", err)
	}

	entry := agentregistry.AuditEntry{
		EventType: "auth.token.issued",
		AgentID:   "test-agent",
		Payload: map[string]string{
			"token":  "super-secret-abc123",
			"secret": "top-secret",
			"apikey": "my-api-key",
			"user":   "alice",
		},
		OccurredAt: time.Now().UTC(),
	}

	if err := auditRepo.Append(ctx, entry); err != nil {
		t.Fatalf("Append: %v", err)
	}

	results, err := auditRepo.ListByEvent(ctx, "auth.token.issued", 1)
	if err != nil {
		t.Fatalf("ListByEvent: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected audit entry")
	}

	p := results[0].Payload
	for _, k := range []string{"token", "secret", "apikey"} {
		if p[k] != "***" {
			t.Errorf("key %q not masked: got %q", k, p[k])
		}
	}
	if p["user"] != "alice" {
		t.Errorf("non-sensitive key 'user' was masked unexpectedly: %q", p["user"])
	}
}

// TestAuditRepo_UpdateRevoked proves migration 0039's REVOKE actually binds.
// PostgreSQL table OWNERS bypass every GRANT/REVOKE unconditionally — the
// migration-running connection (postgres.NewPool's role) always owns every
// table it creates, so testing the REVOKE via that same connection can never
// fail regardless of whether the REVOKE clause is correct (a previous
// version of this test did exactly that and could never have caught a
// regression). This creates a second, genuinely restricted role — CONNECT +
// SELECT/INSERT only, no UPDATE/DELETE — and attempts the tamper through
// THAT role's own connection.
func TestAuditRepo_UpdateRevoked(t *testing.T) {
	ctx, _, auditRepo, dsn := setupAuditDB(t)

	entry := agentregistry.AuditEntry{
		EventType:  "profile.test",
		OccurredAt: time.Now().UTC(),
	}
	if err := auditRepo.Append(ctx, entry); err != nil {
		t.Fatalf("Append: %v", err)
	}

	adminPool := auditRepo.Pool()
	const restrictedRole = "audit_test_restricted"
	if _, err := adminPool.Exec(ctx,
		`CREATE ROLE `+restrictedRole+` LOGIN PASSWORD 'audit_test_restricted_pw'`); err != nil {
		t.Fatalf("create restricted role: %v", err)
	}
	if _, err := adminPool.Exec(ctx,
		`GRANT CONNECT ON DATABASE ukar TO `+restrictedRole); err != nil {
		t.Fatalf("grant connect: %v", err)
	}
	if _, err := adminPool.Exec(ctx,
		`GRANT SELECT, INSERT ON agent_audit_log TO `+restrictedRole); err != nil {
		t.Fatalf("grant select/insert: %v", err)
	}

	restrictedDSN := strings.Replace(dsn, "ukar:ukar@", restrictedRole+":audit_test_restricted_pw@", 1)
	restrictedPool, err := postgres.NewPool(ctx, postgres.Config{DSN: restrictedDSN})
	if err != nil {
		t.Fatalf("connect as restricted role: %v", err)
	}
	defer restrictedPool.Close()

	// Sanity: the restricted role really is connected as itself, not silently
	// falling back to the owner (which would make the assertion below vacuous).
	var currentUser string
	if err := restrictedPool.QueryRow(ctx, `SELECT current_user`).Scan(&currentUser); err != nil {
		t.Fatalf("verify restricted connection: %v", err)
	}
	if currentUser != restrictedRole {
		t.Fatalf("connected as %q, want %q — REVOKE test would be meaningless", currentUser, restrictedRole)
	}

	_, err = restrictedPool.Exec(ctx, `UPDATE agent_audit_log SET event_type = 'tampered'`)
	if err == nil {
		t.Fatal("expected UPDATE to fail due to REVOKE, but it succeeded")
	}
	t.Logf("UPDATE correctly rejected for a genuinely restricted role: %v", err)
}

func TestAuditRepo_AgentDeletePreservesAudit(t *testing.T) {
	ctx, profileRepo, auditRepo, _ := setupAuditDB(t)

	clk := fixedAgentClock{t: time.Now().UTC()}
	p := agentregistry.AgentProfile{
		ID:        "ephemeral-agent",
		Role:      agentregistry.RoleSpecialist,
		Status:    agentregistry.StatusActive,
		CreatedAt: clk.Now(),
		UpdatedAt: clk.Now(),
	}
	if err := profileRepo.Save(ctx, p); err != nil {
		t.Fatalf("Save profile: %v", err)
	}

	entry := agentregistry.AuditEntry{
		EventType:  "profile.activated",
		AgentID:    p.ID,
		OccurredAt: clk.Now(),
	}
	if err := auditRepo.Append(ctx, entry); err != nil {
		t.Fatalf("Append audit: %v", err)
	}

	// Delete the profile — ON DELETE SET NULL should preserve the audit row.
	if err := profileRepo.Delete(ctx, p.ID); err != nil {
		t.Fatalf("Delete profile: %v", err)
	}

	// The entry should still exist but with agent_id = NULL.
	pool := auditRepo.Pool()
	var count int
	err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM agent_audit_log WHERE event_type = 'profile.activated' AND agent_id IS NULL`,
	).Scan(&count)
	if err != nil {
		t.Fatalf("query audit after delete: %v", err)
	}
	if count == 0 {
		t.Error("audit entry was deleted along with the profile — expected ON DELETE SET NULL")
	}
	t.Logf("audit entry preserved with agent_id=NULL after profile delete: PASS")
}
