//go:build integration

package postgres_test

import (
	"context"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestPgWorkspaceRepo_FindByID_CaseInsensitive reproduces the real bug behind
// CD-UKAR-WS-ID-NORMALIZATION against real Postgres: a workspace stored as
// "agent-c" (lowercase, like the roster report) must still resolve when the
// caller asks for "AGENT-C" (a roster alias or a stale UKAR_WORKSPACE_ID env
// var) — the SQL match itself, not just the Go-level comparisons, was
// case-sensitive before the fix.
func TestPgWorkspaceRepo_FindByID_CaseInsensitive(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	w, err := workspace.NewWorkspace("ws-case-fold-lower", "ws-case-fold-lower", "/tmp/ws-case-fold-lower")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(ctx, w); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByID(ctx, "WS-CASE-FOLD-LOWER")
	if err != nil {
		t.Fatalf("FindByID with differing case must still resolve: %v", err)
	}
	if got.ID.String() != "ws-case-fold-lower" {
		t.Errorf("FindByID = %q, want the stored canonical casing %q", got.ID.String(), "ws-case-fold-lower")
	}
}

// TestPgWorkspaceRepo_Register_RejectsCaseCollision guards the invariant the
// case-insensitive fix relies on: no two stored workspace ids may differ only
// by case, or every case-insensitive lookup/authorization check downstream
// becomes ambiguous about which row it means.
func TestPgWorkspaceRepo_Register_RejectsCaseCollision(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)
	svc := appworkspace.NewWorkspaceService(repo, repo)

	if _, err := svc.Register(ctx, "ws-collision-guard", "first", "/tmp/ws-collision-guard-a"); err != nil {
		t.Fatalf("Register (first): %v", err)
	}
	if _, err := svc.Register(ctx, "WS-COLLISION-GUARD", "second", "/tmp/ws-collision-guard-b"); err == nil {
		t.Fatal("Register must reject an id colliding case-insensitively with an existing workspace")
	}
}

// TestPgWorkspaceRepo_Register_IdempotentExactReRegistration guards against
// the collision guard above over-firing: Save is an upsert and bootstrap/
// installer code re-registers the SAME id on every boot — that must keep
// succeeding exactly as it did before the case-collision check was added.
func TestPgWorkspaceRepo_Register_IdempotentExactReRegistration(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)
	svc := appworkspace.NewWorkspaceService(repo, repo)

	if _, err := svc.Register(ctx, "ws-reregister-idempotent", "first", "/tmp/ws-reregister-idempotent"); err != nil {
		t.Fatalf("Register (first): %v", err)
	}
	if _, err := svc.Register(ctx, "ws-reregister-idempotent", "first-updated", "/tmp/ws-reregister-idempotent"); err != nil {
		t.Fatalf("Register (exact re-registration, same id) must stay idempotent: %v", err)
	}
}

// TestPgWorkspaceRepo_AgentAlias_CaseInsensitive reproduces
// CD-WS-CASING-DATA-RECONCILE: the roster's internal workspace-id form is
// always uppercase (agentregistry.NormalizeWorkspace), independent of the
// real stored casing — AgentAlias (read off the roster announce hot path)
// must still find the row when a workspace's canonical id isn't uppercase
// (e.g. "agent-c"), instead of silently returning "".
func TestPgWorkspaceRepo_AgentAlias_CaseInsensitive(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	w, err := workspace.NewWorkspace("agent-alias-lower", "agent-alias-lower", "/tmp/agent-alias-lower")
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	if err := repo.Save(ctx, w); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE workspaces SET agent_alias=$1 WHERE id=$2`, "resident-alias", "agent-alias-lower"); err != nil {
		t.Fatalf("set agent_alias: %v", err)
	}

	alias, err := repo.AgentAlias(ctx, "AGENT-ALIAS-LOWER")
	if err != nil {
		t.Fatalf("AgentAlias with differing case must still resolve: %v", err)
	}
	if alias != "resident-alias" {
		t.Errorf("AgentAlias = %q, want %q", alias, "resident-alias")
	}
}
