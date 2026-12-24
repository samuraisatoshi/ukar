//go:build integration

package postgres_test

// pg_scope_key_integration_test.go — EP-DOMAINMAP-MULTI-ROOT / CD-DOMAINMAP-
// SCOPE-KEY-PERSIST: proves the exact bug scenario end-to-end against a real
// (ephemeral, testcontainers) Postgres — analysing a second scope must never
// prune entities from a different scope of the same workspace, and
// re-analysing the SAME scope with fewer files must still prune correctly
// WITHIN that scope.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func scopeKeyBoot(t *testing.T) (*postgres.PgUnitOfWork, *postgres.PgEntityRepo) {
	t.Helper()
	pool, er, _ := dmBoot(t)
	return postgres.NewPgUnitOfWork(pool), er
}

func scopedEntity(fqn, file, ws string) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, domainmap.EntityKindFunc, fqn, "pkg", file, 1, ws, "", nil)
	if err != nil {
		panic(err)
	}
	return e
}

func scopeSnapshot(ws string) domainmap.Snapshot {
	return domainmap.Snapshot{ID: ws + "-snap", WorkspaceID: ws, CreatedAt: time.Unix(1700000000, 0).UTC()}
}

// TestScopeKey_SecondRootDoesNotPruneFirst is the exact regression scenario:
// analyse scope A (files a1, a2), then scope B (file b1) — B's Persist must
// never see A's files as "stale" and delete them.
func TestScopeKey_SecondRootDoesNotPruneFirst(t *testing.T) {
	uow, er := scopeKeyBoot(t)
	ctx := context.Background()
	const ws = "multi-root-ws"
	scopeA := domainmap.ComputeScopeKey("/repo/backend", "go", domainmap.ExtractModeSyntax)
	scopeB := domainmap.ComputeScopeKey("/repo/frontend", "typescript", domainmap.ExtractModeSyntax)

	entitiesA := []domainmap.CodeEntity{
		scopedEntity("backend.A1", "a1.go", ws),
		scopedEntity("backend.A2", "a2.go", ws),
	}
	if err := uow.Persist(ctx, entitiesA, nil, scopeSnapshot(ws), domainmap.ScopeState{
		WorkspaceID: ws, ScopeKey: scopeA, LastMode: domainmap.ExtractModeSyntax,
		FileList: []string{"a1.go", "a2.go"},
	}); err != nil {
		t.Fatalf("persist scope A: %v", err)
	}

	entitiesB := []domainmap.CodeEntity{scopedEntity("frontend.B1", "b1.ts", ws)}
	if err := uow.Persist(ctx, entitiesB, nil, scopeSnapshot(ws), domainmap.ScopeState{
		WorkspaceID: ws, ScopeKey: scopeB, LastMode: domainmap.ExtractModeSyntax,
		FileList: []string{"b1.ts"},
	}); err != nil {
		t.Fatalf("persist scope B: %v", err)
	}

	for _, fqn := range []string{"backend.A1", "backend.A2", "frontend.B1"} {
		if _, err := er.Get(ctx, fqn, ws); err != nil {
			t.Errorf("entity %q must survive analysing a different scope, got: %v", fqn, err)
		}
	}
}

// TestScopeKey_ReanalyzeSameScopePrunesOnlyThatScope re-analyses scope A with
// a2.go removed — only backend.A2 must be pruned; backend.A1 (still in scope
// A's file list) and frontend.B1 (a different scope entirely) must survive.
func TestScopeKey_ReanalyzeSameScopePrunesOnlyThatScope(t *testing.T) {
	uow, er := scopeKeyBoot(t)
	ctx := context.Background()
	const ws = "multi-root-ws-2"
	scopeA := domainmap.ComputeScopeKey("/repo/backend", "go", domainmap.ExtractModeSyntax)
	scopeB := domainmap.ComputeScopeKey("/repo/frontend", "typescript", domainmap.ExtractModeSyntax)

	if err := uow.Persist(ctx,
		[]domainmap.CodeEntity{scopedEntity("backend.A1", "a1.go", ws), scopedEntity("backend.A2", "a2.go", ws)},
		nil, scopeSnapshot(ws),
		domainmap.ScopeState{WorkspaceID: ws, ScopeKey: scopeA, LastMode: domainmap.ExtractModeSyntax, FileList: []string{"a1.go", "a2.go"}},
	); err != nil {
		t.Fatalf("persist scope A (initial): %v", err)
	}
	if err := uow.Persist(ctx,
		[]domainmap.CodeEntity{scopedEntity("frontend.B1", "b1.ts", ws)},
		nil, scopeSnapshot(ws),
		domainmap.ScopeState{WorkspaceID: ws, ScopeKey: scopeB, LastMode: domainmap.ExtractModeSyntax, FileList: []string{"b1.ts"}},
	); err != nil {
		t.Fatalf("persist scope B: %v", err)
	}

	// Re-analyse scope A: a2.go is gone (renamed/deleted), only a1.go remains.
	if err := uow.Persist(ctx,
		[]domainmap.CodeEntity{scopedEntity("backend.A1", "a1.go", ws)},
		nil, scopeSnapshot(ws),
		domainmap.ScopeState{WorkspaceID: ws, ScopeKey: scopeA, LastMode: domainmap.ExtractModeSyntax, FileList: []string{"a1.go"}},
	); err != nil {
		t.Fatalf("re-persist scope A: %v", err)
	}

	if _, err := er.Get(ctx, "backend.A2", ws); !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("backend.A2 (file removed from its OWN scope) must be pruned, got: %v", err)
	}
	if _, err := er.Get(ctx, "backend.A1", ws); err != nil {
		t.Errorf("backend.A1 (still in scope A's file list) must survive, got: %v", err)
	}
	if _, err := er.Get(ctx, "frontend.B1", ws); err != nil {
		t.Errorf("frontend.B1 (different scope entirely) must survive scope A's re-analysis, got: %v", err)
	}
}
