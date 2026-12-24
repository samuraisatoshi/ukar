//go:build integration

package postgres_test

import (
	"context"
	"testing"

	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestOrchOpsGroupAuthz_matrix is the CD-ORCHOPS-T1 end-to-end security regression.
// It wires the REAL authorizer that BOTH the kanban write gate (CD-ORCHOPS-A1) and
// the cardtask.dispatch gate (CD-ORCHOPS-B2) delegate to — the pg WorkspaceRepository
// + WorkspaceDepRepository behind WorkspaceAuthService.IsAuthorized — over a container
// DB seeded with an orchestrator, two components and an unrelated standalone.
//
// It proves the group is the ACTOR-authorization boundary: an orchestrator may act on
// its own components, siblings and components may NOT act sideways or upward without an
// explicit link, and a non-member is always denied. This is "Model A": only the ACTOR
// crosses workspaces; the resource (card/sprint) stays scoped to its own workspace by
// the composite PK, so a sprint of another workspace is still rejected at the resource
// layer regardless of who the actor is.
func TestOrchOpsGroupAuthz_matrix(t *testing.T) {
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

	save("OO-ORCH", "/oo/orch", domainws.TypeOrchestrator, "")
	save("OO-C1", "/oo/c1", domainws.TypeComponent, "OO-ORCH")
	save("OO-C2", "/oo/c2", domainws.TypeComponent, "OO-ORCH")
	save("OO-OUT", "/oo/out", domainws.TypeStandalone, "")

	authz := wsapp.NewWorkspaceAuthService(repo, repo)

	must := func(actor, target string, want bool) {
		t.Helper()
		got, err := authz.IsAuthorized(ctx, actor, target)
		if err != nil {
			t.Fatalf("IsAuthorized(%s,%s): %v", actor, target, err)
		}
		if got != want {
			t.Errorf("IsAuthorized(%s,%s) = %v; want %v", actor, target, got, want)
		}
	}

	// Orchestrator is the authorized ACTOR over its components.
	must("OO-ORCH", "OO-C1", true)
	must("OO-ORCH", "OO-C2", true)
	// Self is always allowed.
	must("OO-C1", "OO-C1", true)
	must("OO-ORCH", "OO-ORCH", true)
	// A non-member (another group) is denied to the orchestrator.
	must("OO-ORCH", "OO-OUT", false)
	// Siblings do NOT authorize each other; only the orchestrator descends.
	must("OO-C1", "OO-C2", false)
	// A component does NOT climb to its orchestrator without an explicit link.
	must("OO-C1", "OO-ORCH", false)

	// An explicit dependency link makes an otherwise-denied pair authorized
	// (workspace_link), without widening the parent/sibling rules above.
	if err := repo.SaveDep(ctx, domainws.WorkspaceDep{
		SourceID: "OO-ORCH", TargetID: "OO-OUT", DepType: "component",
	}); err != nil {
		t.Fatalf("SaveDep: %v", err)
	}
	must("OO-ORCH", "OO-OUT", true)
	// The link is directional: the reverse pair stays denied.
	must("OO-OUT", "OO-ORCH", false)
}
