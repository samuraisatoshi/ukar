//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func TestPgDomainRootRepo_AddListRemove(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgDomainRootRepo(pool)
	const ws = "domain-root-ws"

	if got, err := repo.List(ctx, ws); err != nil || len(got) != 0 {
		t.Fatalf("List on empty workspace: got %v, err %v", got, err)
	}

	backend := domainmap.DomainRoot{WorkspaceID: ws, Name: "backend-go", Path: "/repo/backend", Language: "go"}
	frontend := domainmap.DomainRoot{WorkspaceID: ws, Name: "frontend-ts", Path: "/repo/frontend", Language: "typescript"}
	if err := repo.Add(ctx, backend); err != nil {
		t.Fatalf("Add backend: %v", err)
	}
	if err := repo.Add(ctx, frontend); err != nil {
		t.Fatalf("Add frontend: %v", err)
	}

	got, err := repo.List(ctx, ws)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("List: got %d roots, want 2: %+v", len(got), got)
	}

	// Add again with a changed Path — must upsert, not duplicate.
	backend.Path = "/repo/backend-renamed"
	if err := repo.Add(ctx, backend); err != nil {
		t.Fatalf("re-Add backend: %v", err)
	}
	got, err = repo.List(ctx, ws)
	if err != nil {
		t.Fatalf("List after upsert: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("List after upsert: got %d roots, want 2 (upsert must not duplicate): %+v", len(got), got)
	}
	for _, r := range got {
		if r.Name == "backend-go" && r.Path != "/repo/backend-renamed" {
			t.Errorf("backend-go Path not upserted: got %q", r.Path)
		}
	}

	if err := repo.Remove(ctx, ws, "backend-go"); err != nil {
		t.Fatalf("Remove backend: %v", err)
	}
	got, err = repo.List(ctx, ws)
	if err != nil {
		t.Fatalf("List after remove: %v", err)
	}
	if len(got) != 1 || got[0].Name != "frontend-ts" {
		t.Fatalf("List after remove: got %+v, want only frontend-ts", got)
	}

	if err := repo.Remove(ctx, ws, "does-not-exist"); !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("Remove non-existent: expected ErrNotFound, got %v", err)
	}
}

// TestPgDomainRootRepo_CrossWorkspaceIsolation is the regression test for
// CD-DOMAINMAP-ROOTS-HARDENING round-1 review Major #2: the unit-level
// isolation test in domain_root_service_test.go only exercises the FAKE
// repo's own workspace filter, so it's vacuous against the real invariant —
// the `WHERE workspace_id = $1` clause in List (pg_domain_root_repo.go). A
// mutated WHERE clause (e.g. `WHERE (workspace_id = $1 OR true)`) still
// passes every unit test and the whole default `go test ./...` suite,
// because this file is the only place the real SQL executes. Two
// workspaces registering the SAME name must not see each other's root.
func TestPgDomainRootRepo_CrossWorkspaceIsolation(t *testing.T) {
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgDomainRootRepo(pool)
	const wsA = "domain-root-ws-a"
	const wsB = "domain-root-ws-b"

	if err := repo.Add(ctx, domainmap.DomainRoot{WorkspaceID: wsA, Name: "backend-go", Path: "/repo/a-backend", Language: "go"}); err != nil {
		t.Fatalf("Add(wsA): %v", err)
	}
	if err := repo.Add(ctx, domainmap.DomainRoot{WorkspaceID: wsB, Name: "backend-go", Path: "/repo/b-backend", Language: "python"}); err != nil {
		t.Fatalf("Add(wsB): %v", err)
	}

	rootsA, err := repo.List(ctx, wsA)
	if err != nil {
		t.Fatalf("List(wsA): %v", err)
	}
	if len(rootsA) != 1 || rootsA[0].Path != "/repo/a-backend" {
		t.Fatalf("List(wsA) leaked another workspace's root: got %+v, want only /repo/a-backend", rootsA)
	}

	rootsB, err := repo.List(ctx, wsB)
	if err != nil {
		t.Fatalf("List(wsB): %v", err)
	}
	if len(rootsB) != 1 || rootsB[0].Path != "/repo/b-backend" {
		t.Fatalf("List(wsB) leaked another workspace's root: got %+v, want only /repo/b-backend", rootsB)
	}

	if err := repo.Remove(ctx, wsA, "backend-go"); err != nil {
		t.Fatalf("Remove(wsA): %v", err)
	}
	rootsB, err = repo.List(ctx, wsB)
	if err != nil {
		t.Fatalf("List(wsB) after Remove(wsA): %v", err)
	}
	if len(rootsB) != 1 || rootsB[0].Path != "/repo/b-backend" {
		t.Fatalf("Remove(wsA, \"backend-go\") must not affect wsB's same-named root: got %+v", rootsB)
	}
}
