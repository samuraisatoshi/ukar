//go:build integration

package postgres_test

// pg_analyze_scope_key_integration_test.go — CD-DOMAINMAP-SCOPE-KEY-SERVICE:
// end-to-end proof that AnalyzeService.Analyze itself (not a manually built
// ScopeState, as in pg_scope_key_integration_test.go) computes ScopeKey and
// never lets a second root's analyze prune the first root's entities, and
// that re-analysing the SAME scope still prunes only that scope's own stale
// files (code-review finding #9: the original version of this file only
// proved cross-root survival, not that same-scope pruning still works when
// routed through the real service rather than a hand-built ScopeState).

import (
	"context"
	"errors"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// fixedExtractExtractor returns a preset ExtractResult regardless of opts —
// lets the test control exactly which entities/files a given Analyze call
// "discovers" without depending on real tree-sitter parsing of real files.
type fixedExtractExtractor struct {
	result domainmap.ExtractResult
}

func (f fixedExtractExtractor) Extract(_ context.Context, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return f.result, nil
}

func analyzeExtractEntity(fqn, file, ws string) domainmap.CodeEntity {
	e, err := domainmap.NewCodeEntity(fqn, domainmap.EntityKindFunc, fqn, "pkg", file, 1, ws, "", nil)
	if err != nil {
		panic(err)
	}
	return e
}

// TestAnalyzeService_TwoRootsDoNotPruneEachOther calls the REAL
// AnalyzeService.Analyze (not a hand-built ScopeState) twice with different
// roots against a real, ephemeral Postgres — proving the service-level fix
// (ScopeKey computed from opts) actually reaches the storage layer.
func TestAnalyzeService_TwoRootsDoNotPruneEachOther(t *testing.T) {
	pool, er, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "analyze-multi-root-ws"

	uow := postgres.NewPgUnitOfWork(pool)
	newSvc := func(entities []domainmap.CodeEntity) *dmapp.AnalyzeService {
		return dmapp.NewAnalyzeService(
			fixedExtractExtractor{result: domainmap.ExtractResult{Entities: entities}},
			uow, dmapp.Config{},
		)
	}

	svcA := newSvc([]domainmap.CodeEntity{
		analyzeExtractEntity("backend.A1", "a1.go", ws),
		analyzeExtractEntity("backend.A2", "a2.go", ws),
	})
	optsA := domainmap.ExtractOptions{WorkspaceID: ws, Root: "/repo/backend", Language: "go", Mode: domainmap.ExtractModeSyntax}
	if _, err := svcA.Analyze(ctx, optsA); err != nil {
		t.Fatalf("Analyze scope A: %v", err)
	}

	svcB := newSvc([]domainmap.CodeEntity{analyzeExtractEntity("frontend.B1", "b1.ts", ws)})
	optsB := domainmap.ExtractOptions{WorkspaceID: ws, Root: "/repo/frontend", Language: "typescript", Mode: domainmap.ExtractModeSyntax}
	if _, err := svcB.Analyze(ctx, optsB); err != nil {
		t.Fatalf("Analyze scope B: %v", err)
	}

	for _, fqn := range []string{"backend.A1", "backend.A2", "frontend.B1"} {
		if _, err := er.Get(ctx, fqn, ws); err != nil {
			t.Errorf("entity %q must survive analysing a different root via the REAL AnalyzeService, got: %v", fqn, err)
		}
	}
}

// TestAnalyzeService_ReanalyzeSameScopePrunesOnlyThatScope proves the
// complementary half of the wiring fix via the REAL AnalyzeService: pruning
// still works within a scope (a file genuinely removed from its own scope
// must still be deleted), and doing so must not touch a sibling scope's
// entities. This catches two opposite mutations of the ScopeKey wiring that
// TwoRootsDoNotPruneEachOther alone would miss (verified by manual mutation
// testing against a real Postgres): a ScopeKey collapsed back to a constant
// makes scope A and scope B share one dm_scope_state row, so re-analysing A
// (step 3) diffs against B's file_list and prunes frontend.B1 out from under
// it — fails the frontend.B1 assertion (pruning got too WIDE, cross-scope).
// A ScopeKey made spuriously unique per call (e.g. salted with a
// timestamp/uuid) means step 3's lookup of "the previous run of this scope"
// never finds step 1's row, so nothing is diffed and backend.A2 — genuinely
// dropped from scope A's own file list — is never pruned — fails the
// backend.A2 assertion (pruning got too NARROW, silently disabled).
func TestAnalyzeService_ReanalyzeSameScopePrunesOnlyThatScope(t *testing.T) {
	pool, er, _ := dmBoot(t)
	ctx := context.Background()
	const ws = "analyze-reanalyze-ws"

	uow := postgres.NewPgUnitOfWork(pool)
	newSvc := func(entities []domainmap.CodeEntity) *dmapp.AnalyzeService {
		return dmapp.NewAnalyzeService(
			fixedExtractExtractor{result: domainmap.ExtractResult{Entities: entities}},
			uow, dmapp.Config{},
		)
	}
	optsA := domainmap.ExtractOptions{WorkspaceID: ws, Root: "/repo/backend", Language: "go", Mode: domainmap.ExtractModeSyntax}
	optsB := domainmap.ExtractOptions{WorkspaceID: ws, Root: "/repo/frontend", Language: "typescript", Mode: domainmap.ExtractModeSyntax}

	if _, err := newSvc([]domainmap.CodeEntity{
		analyzeExtractEntity("backend.A1", "a1.go", ws),
		analyzeExtractEntity("backend.A2", "a2.go", ws),
	}).Analyze(ctx, optsA); err != nil {
		t.Fatalf("Analyze scope A (initial): %v", err)
	}
	if _, err := newSvc([]domainmap.CodeEntity{
		analyzeExtractEntity("frontend.B1", "b1.ts", ws),
	}).Analyze(ctx, optsB); err != nil {
		t.Fatalf("Analyze scope B: %v", err)
	}

	// Re-analyse scope A: a2.go is gone (renamed/deleted), only a1.go remains.
	if _, err := newSvc([]domainmap.CodeEntity{
		analyzeExtractEntity("backend.A1", "a1.go", ws),
	}).Analyze(ctx, optsA); err != nil {
		t.Fatalf("re-Analyze scope A: %v", err)
	}

	if _, err := er.Get(ctx, "backend.A2", ws); !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("backend.A2 (file removed from its OWN scope) must be pruned by the REAL AnalyzeService, got: %v", err)
	}
	if _, err := er.Get(ctx, "backend.A1", ws); err != nil {
		t.Errorf("backend.A1 (still in scope A's file list) must survive, got: %v", err)
	}
	if _, err := er.Get(ctx, "frontend.B1", ws); err != nil {
		t.Errorf("frontend.B1 (different scope entirely) must survive scope A's re-analysis, got: %v", err)
	}
}
