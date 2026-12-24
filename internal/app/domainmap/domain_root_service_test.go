package dmapp_test

import (
	"context"
	"errors"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// fakeDomainRootRepo is an in-memory domainmap.DomainRootRepo for testing DomainRootService.
type fakeDomainRootRepo struct {
	roots map[string]domainmap.DomainRoot // keyed by workspaceID+"|"+name
}

func newFakeDomainRootRepo() *fakeDomainRootRepo {
	return &fakeDomainRootRepo{roots: map[string]domainmap.DomainRoot{}}
}

func (f *fakeDomainRootRepo) key(ws, name string) string { return ws + "|" + name }

func (f *fakeDomainRootRepo) Add(_ context.Context, r domainmap.DomainRoot) error {
	f.roots[f.key(r.WorkspaceID, r.Name)] = r
	return nil
}

func (f *fakeDomainRootRepo) List(_ context.Context, workspaceID string) ([]domainmap.DomainRoot, error) {
	out := make([]domainmap.DomainRoot, 0)
	for _, r := range f.roots {
		if r.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeDomainRootRepo) Remove(_ context.Context, workspaceID, name string) error {
	k := f.key(workspaceID, name)
	if _, ok := f.roots[k]; !ok {
		return domainmap.ErrNotFound
	}
	delete(f.roots, k)
	return nil
}

func TestDomainRootService_AddRoot_ValidatesViaDomain(t *testing.T) {
	svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	if _, err := svc.AddRoot(context.Background(), "ws", "", "/repo/backend", ""); !errors.Is(err, domainmap.ErrEmptyRootName) {
		t.Errorf("expected ErrEmptyRootName, got %v", err)
	}
	if _, err := svc.AddRoot(context.Background(), "ws", "back/end", "/repo/backend", ""); !errors.Is(err, domainmap.ErrInvalidRootName) {
		t.Errorf("expected ErrInvalidRootName, got %v", err)
	}
}

func TestDomainRootService_AddListRemove(t *testing.T) {
	svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	ctx := context.Background()

	if _, err := svc.AddRoot(ctx, "ws", "backend-go", "/repo/backend", "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	roots, err := svc.ListRoots(ctx, "ws")
	if err != nil || len(roots) != 1 {
		t.Fatalf("ListRoots: got %+v, err %v", roots, err)
	}
	if err := svc.RemoveRoot(ctx, "ws", "backend-go"); err != nil {
		t.Fatalf("RemoveRoot: %v", err)
	}
	roots, err = svc.ListRoots(ctx, "ws")
	if err != nil || len(roots) != 0 {
		t.Fatalf("ListRoots after remove: got %+v, err %v", roots, err)
	}
}

func TestDomainRootService_ResolveRootName(t *testing.T) {
	svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	ctx := context.Background()
	if _, err := svc.AddRoot(ctx, "ws", "backend-go", "/repo/backend", "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	path, lang, err := svc.ResolveRootName(ctx, "ws", "backend-go")
	if err != nil {
		t.Fatalf("ResolveRootName: %v", err)
	}
	if path != "/repo/backend" || lang != "go" {
		t.Errorf("ResolveRootName: got path=%q lang=%q, want /repo/backend, go", path, lang)
	}

	if _, _, err := svc.ResolveRootName(ctx, "ws", "does-not-exist"); !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("expected ErrNotFound for unregistered name, got %v", err)
	}
}

// TestDomainRootService_AddRoot_RejectsOverlap is the regression test for
// CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS resíduo 1: registering a root whose
// path nests inside (or contains) an already-registered root must fail,
// since dm_entities has no scope_key column to keep a shared file's rows
// straight between the two scopes on prune.
func TestDomainRootService_AddRoot_RejectsOverlap(t *testing.T) {
	ctx := context.Background()

	t.Run("child registered after parent is rejected", func(t *testing.T) {
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws", "repo", "/repo", ""); err != nil {
			t.Fatalf("AddRoot(parent): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws", "backend", "/repo/backend", "go"); !errors.Is(err, domainmap.ErrOverlappingRootPath) {
			t.Errorf("expected ErrOverlappingRootPath, got %v", err)
		}
	})

	t.Run("parent registered after child is rejected", func(t *testing.T) {
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws", "backend", "/repo/backend", "go"); err != nil {
			t.Fatalf("AddRoot(child): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws", "repo", "/repo", ""); !errors.Is(err, domainmap.ErrOverlappingRootPath) {
			t.Errorf("expected ErrOverlappingRootPath, got %v", err)
		}
	})

	t.Run("sibling directories are still allowed", func(t *testing.T) {
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws", "backend", "/repo/backend", "go"); err != nil {
			t.Fatalf("AddRoot(backend): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws", "frontend", "/repo/frontend", "typescript"); err != nil {
			t.Errorf("sibling root must be allowed, got %v", err)
		}
	})

	t.Run("same path under a different name/language is still allowed", func(t *testing.T) {
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws", "api-go", "/repo/shared", "go"); err != nil {
			t.Fatalf("AddRoot(api-go): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws", "api-ts", "/repo/shared", "typescript"); err != nil {
			t.Errorf("identical path under a different name must be allowed, got %v", err)
		}
	})

	t.Run("overlap check is scoped per workspace", func(t *testing.T) {
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws-a", "repo", "/repo", ""); err != nil {
			t.Fatalf("AddRoot(ws-a): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws-b", "backend", "/repo/backend", "go"); err != nil {
			t.Errorf("overlap in a DIFFERENT workspace must not be rejected, got %v", err)
		}
	})

	t.Run("re-adding the SAME name with an edited path is allowed (upsert, not overlap)", func(t *testing.T) {
		// repo.Add is ON CONFLICT (workspace_id, name) DO UPDATE — re-adding
		// "backend" with a new path is the documented way to move/rename a
		// root, not a second registration. Without excluding the root's own
		// prior entry by Name, this would be rejected as "overlaps with
		// itself" (round-1 review Major #1).
		svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())
		if _, err := svc.AddRoot(ctx, "ws", "backend", "/repo", ""); err != nil {
			t.Fatalf("AddRoot(initial): %v", err)
		}
		if _, err := svc.AddRoot(ctx, "ws", "backend", "/repo/backend", "go"); err != nil {
			t.Errorf("editing the SAME name's path must be allowed, got %v", err)
		}
	})
}

// TestDomainRootService_ForwardsCallerWorkspaceIDVerbatim proves the one
// property this unit test CAN prove: ResolveRootName/ListRoots forward the
// caller's workspaceID argument straight through to repo.List, rather than
// silently dropping it or substituting a fixed/empty value. It does NOT
// prove real cross-workspace isolation — actual isolation depends entirely
// on the repo implementation's WHERE clause (pg_domain_root_repo.go), and
// this test's fakeDomainRootRepo does its own workspaceID filtering, so a
// mutated production WHERE clause (e.g. `WHERE (workspace_id = $1 OR
// true)`) would still pass this test and the whole default `go test ./...`
// suite (round-1 review Major #2 — renamed from
// TestDomainRootService_CrossWorkspaceIsolation, which claimed more than
// this test can actually verify). The real isolation invariant is asserted
// against the live SQL in
// TestPgDomainRootRepo_CrossWorkspaceIsolation
// (pg_domain_root_repo_integration_test.go, build tag `integration`).
func TestDomainRootService_ForwardsCallerWorkspaceIDVerbatim(t *testing.T) {
	ctx := context.Background()
	svc := dmapp.NewDomainRootService(newFakeDomainRootRepo())

	if _, err := svc.AddRoot(ctx, "ws-a", "backend-go", "/repo/a-backend", "go"); err != nil {
		t.Fatalf("AddRoot(ws-a): %v", err)
	}
	if _, err := svc.AddRoot(ctx, "ws-b", "backend-go", "/repo/b-backend", "python"); err != nil {
		t.Fatalf("AddRoot(ws-b): %v", err)
	}

	t.Run("ResolveRootName only sees its own workspace's root", func(t *testing.T) {
		path, lang, err := svc.ResolveRootName(ctx, "ws-a", "backend-go")
		if err != nil {
			t.Fatalf("ResolveRootName(ws-a): %v", err)
		}
		if path != "/repo/a-backend" || lang != "go" {
			t.Errorf("ResolveRootName(ws-a) leaked ws-b's root: got path=%q lang=%q, want /repo/a-backend, go", path, lang)
		}

		path, lang, err = svc.ResolveRootName(ctx, "ws-b", "backend-go")
		if err != nil {
			t.Fatalf("ResolveRootName(ws-b): %v", err)
		}
		if path != "/repo/b-backend" || lang != "python" {
			t.Errorf("ResolveRootName(ws-b) leaked ws-a's root: got path=%q lang=%q, want /repo/b-backend, python", path, lang)
		}
	})

	t.Run("a workspace with no roots of its own resolves nothing, even with a same-named root elsewhere", func(t *testing.T) {
		if _, _, err := svc.ResolveRootName(ctx, "ws-c", "backend-go"); !errors.Is(err, domainmap.ErrNotFound) {
			t.Errorf("ResolveRootName(ws-c) must not resolve ws-a/ws-b's \"backend-go\": got err=%v, want ErrNotFound", err)
		}
	})

	t.Run("ListRoots only lists its own workspace's roots", func(t *testing.T) {
		rootsA, err := svc.ListRoots(ctx, "ws-a")
		if err != nil {
			t.Fatalf("ListRoots(ws-a): %v", err)
		}
		if len(rootsA) != 1 || rootsA[0].Path != "/repo/a-backend" {
			t.Errorf("ListRoots(ws-a) leaked another workspace's roots: got %+v", rootsA)
		}

		rootsB, err := svc.ListRoots(ctx, "ws-b")
		if err != nil {
			t.Fatalf("ListRoots(ws-b): %v", err)
		}
		if len(rootsB) != 1 || rootsB[0].Path != "/repo/b-backend" {
			t.Errorf("ListRoots(ws-b) leaked another workspace's roots: got %+v", rootsB)
		}

		rootsC, err := svc.ListRoots(ctx, "ws-c")
		if err != nil {
			t.Fatalf("ListRoots(ws-c): %v", err)
		}
		if len(rootsC) != 0 {
			t.Errorf("ListRoots(ws-c) must be empty, got %+v", rootsC)
		}
	})
}
