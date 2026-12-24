//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestConformanceChecker_Integration exercises PgConformanceChecker against a
// real pgvector Postgres container. It reuses dmBoot (defined in
// pg_domainmap_integration_test.go) to start the container and obtain entity /
// relation repos. Skip is clean when the container runtime is unavailable.
func TestConformanceChecker_Integration(t *testing.T) {
	pool, er, rr := dmBoot(t)
	ctx := context.Background()

	cr := postgres.NewContractRepo(pool)
	checker := postgres.NewConformanceChecker(pool)

	// -------------------------------------------------------------------------
	// R1: contract-has-implementor
	// -------------------------------------------------------------------------

	t.Run("R1_NoImplementor_ShouldFail", func(t *testing.T) {
		ws := "ws-conf-r1-fail"
		contract := domainmap.Contract{
			ID:           "contract-r1-fail",
			WorkspaceID:  ws,
			Name:         "ContractNoImpl",
			InterfaceFQN: "mymod/internal/domain.NoImplInterface",
		}
		if err := cr.Save(ctx, contract); err != nil {
			t.Fatalf("Save contract: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r1 := confFindResult(t, results, "contract-has-implementor")
		if r1.Passed {
			t.Error("R1 no-implementor: want Passed=false, got true")
		}
		if len(r1.Violations) == 0 {
			t.Error("R1 no-implementor: expected ≥1 violation, got 0")
		}
		confLogViolations(t, "R1 no-implementor", r1.Violations)
	})

	t.Run("R1_WithImplementor_ShouldPass", func(t *testing.T) {
		ws := "ws-conf-r1-pass"
		contract := domainmap.Contract{
			ID:           "contract-r1-pass",
			WorkspaceID:  ws,
			Name:         "ContractWithImpl",
			InterfaceFQN: "mymod/internal/domain.HasImplInterface",
		}
		if err := cr.Save(ctx, contract); err != nil {
			t.Fatalf("Save contract: %v", err)
		}

		// Add an implements relation pointing to the contract's interface.
		rel := testRelation(ws,
			"mymod/internal/infra.ConcreteImpl",
			"mymod/internal/domain.HasImplInterface",
			domainmap.RelationKindImplements,
		)
		if err := rr.Save(ctx, rel); err != nil {
			t.Fatalf("Save implements relation: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r1 := confFindResult(t, results, "contract-has-implementor")
		if !r1.Passed {
			t.Errorf("R1 with-implementor: want Passed=true, got false; violations: %v", r1.Violations)
		}
	})

	// -------------------------------------------------------------------------
	// R2: ddd-layering
	// -------------------------------------------------------------------------

	t.Run("R2_DomainImportsInfra_ShouldFail", func(t *testing.T) {
		ws := "ws-conf-r2"

		// Import edge: domain package → infra package (forbidden).
		rel := testRelation(ws,
			"mymod/internal/domain/foo.Handler",
			"mymod/internal/infra/postgres.Store",
			domainmap.RelationKindImports,
		)
		if err := rr.Save(ctx, rel); err != nil {
			t.Fatalf("Save import relation: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r2 := confFindResult(t, results, "ddd-layering")
		if r2.Passed {
			t.Error("R2 domain→infra: want Passed=false, got true")
		}
		if len(r2.Violations) == 0 {
			t.Error("R2 domain→infra: expected ≥1 violation, got 0")
		}
		confLogViolations(t, "R2 domain→infra", r2.Violations)
	})

	t.Run("R2_LegalImport_ShouldPass", func(t *testing.T) {
		ws := "ws-conf-r2-ok"

		// Legal edge: app → infra (not a domain→outer violation).
		rel := testRelation(ws,
			"mymod/internal/app.Service",
			"mymod/internal/infra/postgres.Repo",
			domainmap.RelationKindImports,
		)
		if err := rr.Save(ctx, rel); err != nil {
			t.Fatalf("Save legal import: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r2 := confFindResult(t, results, "ddd-layering")
		if !r2.Passed {
			t.Errorf("R2 legal import: want Passed=true, got false; violations: %v", r2.Violations)
		}
	})

	// -------------------------------------------------------------------------
	// R3: orphan-entity
	// -------------------------------------------------------------------------

	t.Run("R3_OrphanEntity_ShouldFail", func(t *testing.T) {
		ws := "ws-conf-r3"

		// Save a func entity with no relations.
		orphan := testEntity("lonely/pkg.OrphanFunc", domainmap.EntityKindFunc, ws)
		if err := er.Save(ctx, orphan); err != nil {
			t.Fatalf("Save orphan entity: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r3 := confFindResult(t, results, "orphan-entity")
		if r3.Passed {
			t.Error("R3 orphan: want Passed=false, got true")
		}
		if len(r3.Violations) == 0 {
			t.Error("R3 orphan: expected ≥1 violation, got 0")
		}
		confLogViolations(t, "R3 orphan", r3.Violations)
	})

	t.Run("R3_ConnectedEntity_ShouldPass", func(t *testing.T) {
		ws := "ws-conf-r3-ok"

		// Save two func entities connected by a calls relation — neither is orphan.
		caller := testEntity("pkg.Caller", domainmap.EntityKindFunc, ws)
		callee := testEntity("pkg.Callee", domainmap.EntityKindFunc, ws)
		if err := er.Save(ctx, caller); err != nil {
			t.Fatalf("Save caller: %v", err)
		}
		if err := er.Save(ctx, callee); err != nil {
			t.Fatalf("Save callee: %v", err)
		}
		rel := testRelation(ws, "pkg.Caller", "pkg.Callee", domainmap.RelationKindCalls)
		if err := rr.Save(ctx, rel); err != nil {
			t.Fatalf("Save calls relation: %v", err)
		}

		results, err := checker.Check(ctx, ws)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}

		r3 := confFindResult(t, results, "orphan-entity")
		if !r3.Passed {
			t.Errorf("R3 connected: want Passed=true, got false; violations: %v", r3.Violations)
		}
	})
}

// ---------------------------------------------------------------------------
// Local helpers (prefixed conf to avoid collision with existing test helpers)
// ---------------------------------------------------------------------------

// confFindResult locates the ConformanceResult with the given rule name.
// Fails the test immediately if the rule is not present.
func confFindResult(t *testing.T, results []domainmap.ConformanceResult, rule string) domainmap.ConformanceResult {
	t.Helper()
	for _, r := range results {
		if r.Rule == rule {
			return r
		}
	}
	t.Fatalf("rule %q not found in results (got: %v)", rule, confRuleNames(results))
	return domainmap.ConformanceResult{}
}

func confRuleNames(results []domainmap.ConformanceResult) []string {
	names := make([]string, len(results))
	for i, r := range results {
		names[i] = r.Rule
	}
	return names
}

func confLogViolations(t *testing.T, label string, vs []domainmap.Violation) {
	t.Helper()
	for _, v := range vs {
		t.Logf("[%s] violation fqn=%q msg=%q", label, v.FQN, v.Message)
	}
}
