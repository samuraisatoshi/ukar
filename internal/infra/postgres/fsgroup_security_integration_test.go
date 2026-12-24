//go:build integration

package postgres_test

import (
	"context"
	"testing"

	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/pathsafe"
	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestFSGroupSecurity_realChain is the CD-FSGRP-T2 end-to-end security regression:
// it wires the REAL chain — pg WorkspaceRepository.FindGroupMembers → app/workspace
// GroupRootsResolver → pathsafe.ConfineToGroup — over a container DB seeded with an
// orchestrator, two components and an unrelated standalone. It proves the group is
// the security boundary: a component reaches siblings + orchestrator, never another
// group; a standalone stays isolated (EP-122 preserved); traversal is rejected.
func TestFSGroupSecurity_realChain(t *testing.T) {
	pool := kbBoot(t)
	ctx := context.Background()
	repo := postgres.NewPgWorkspaceRepo(pool)

	save := func(id, dir string, typ domainws.WorkspaceType, parent string) {
		t.Helper()
		w, err := domainws.NewWorkspace(id, id, dir)
		if err != nil {
			t.Fatalf("NewWorkspace(%s): %v", id, err)
		}
		w.WorkspaceType = typ
		w.ParentWorkspaceID = parent
		if err := repo.Save(ctx, w); err != nil {
			t.Fatalf("Save(%s): %v", id, err)
		}
	}

	save("FSEC-ORCH", "/fsec/orch", domainws.TypeOrchestrator, "")
	save("FSEC-C1", "/fsec/c1", domainws.TypeComponent, "FSEC-ORCH")
	save("FSEC-C2", "/fsec/c2", domainws.TypeComponent, "FSEC-ORCH")
	save("FSEC-OUT", "/fsec/out", domainws.TypeStandalone, "")
	if err := repo.SaveDep(ctx, domainws.WorkspaceDep{
		SourceID: "FSEC-ORCH", TargetID: "FSEC-C1", DepType: "component",
	}); err != nil {
		t.Fatalf("SaveDep: %v", err)
	}

	resolver := wsapp.NewGroupRootsResolver(repo)

	roots, err := resolver.RootsForWorkspace(ctx, "FSEC-C1")
	if err != nil {
		t.Fatalf("RootsForWorkspace(FSEC-C1): %v", err)
	}
	if len(roots) == 0 || roots[0] != "/fsec/c1" {
		t.Fatalf("request root must be first, got %v", roots)
	}

	mustOK := func(path, want string) {
		t.Helper()
		got, err := pathsafe.ConfineToGroup(roots, path)
		if err != nil || got != want {
			t.Errorf("ConfineToGroup(%q) = %q err=%v; want %q", path, got, err, want)
		}
	}
	mustBlock := func(path string) {
		t.Helper()
		if _, err := pathsafe.ConfineToGroup(roots, path); err == nil {
			t.Errorf("ConfineToGroup(%q) must be blocked", path)
		}
	}

	mustOK("/fsec/c2/shared.go", "/fsec/c2/shared.go") // sibling component
	mustOK("/fsec/orch/build.go", "/fsec/orch/build.go") // orchestrator
	mustOK("rel.go", "/fsec/c1/rel.go")                  // relative → request root
	mustBlock("/fsec/out/secret.go")                     // another group
	mustBlock("../../etc/passwd")                        // traversal

	// Standalone outsider: group of one; must not reach the orchestrator.
	outRoots, err := resolver.RootsForWorkspace(ctx, "FSEC-OUT")
	if err != nil {
		t.Fatalf("RootsForWorkspace(FSEC-OUT): %v", err)
	}
	if len(outRoots) != 1 || outRoots[0] != "/fsec/out" {
		t.Fatalf("standalone must be a group of one, got %v", outRoots)
	}
	if _, err := pathsafe.ConfineToGroup(outRoots, "/fsec/orch/build.go"); err == nil {
		t.Error("standalone outsider must NOT reach the orchestrator (EP-122 isolation preserved)")
	}
}
