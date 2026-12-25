package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// compile-time assertion: PgConformanceChecker must implement domainmap.ConformanceChecker.
var _ domainmap.ConformanceChecker = (*PgConformanceChecker)(nil)

// PgConformanceChecker is a pgx-backed implementation of domainmap.ConformanceChecker.
// It evaluates three SQL-based conformance rules over a workspace and returns
// one ConformanceResult per rule.
//
// Rules:
//
//	R1 contract-has-implementor: every dm_contracts.interface_fqn must have at
//	   least one dm_relations row with kind='implements' and to_fqn=interface_fqn.
//	R2 ddd-layering: no dm_relations row with kind='imports' may connect a
//	   from_fqn containing "/internal/domain" to a to_fqn containing
//	   "/internal/infra" or "/internal/app" (inner layer → outer layer is
//	   forbidden by DDD).
//	R3 orphan-entity: dm_entities rows of kind 'func', 'method', or 'type' with
//	   no associated relation (neither from_fqn nor to_fqn). Entities whose file
//	   path ends in .js, .ts, .mjs, or .cjs are excluded: TypeScript/JavaScript
//	   bundles are not relation-analysed by the extractor, so every TS function
//	   would otherwise appear as a false-positive orphan.
//
// All SQL is fully parametrized (OWASP — no string concatenation).
type PgConformanceChecker struct {
	pool *pgxpool.Pool
}

// NewConformanceChecker returns a PgConformanceChecker backed by pool.
// The caller owns the pool lifetime; the checker does not call pool.Close.
func NewConformanceChecker(pool *pgxpool.Pool) *PgConformanceChecker {
	return &PgConformanceChecker{pool: pool}
}

// conformanceRule names one rule and the method that evaluates it.
type conformanceRule struct {
	name string
	eval func(context.Context, string) (domainmap.ConformanceResult, error)
}

// registry is the production list of rules, in the order Check reports them.
func (c *PgConformanceChecker) registry() []conformanceRule {
	return []conformanceRule{
		{name: "contract-has-implementor", eval: c.checkR1ContractHasImplementor},
		{name: "ddd-layering", eval: c.checkR2DDDLayering},
		{name: "orphan-entity", eval: c.checkR3OrphanEntity},
		{name: "unregistered-cloud-object", eval: c.checkR4UnregisteredCloudObject},
		{name: "config-without-context", eval: c.checkR5ConfigWithoutContext},
	}
}

// RuleNames returns the ids of the registered rules, in the order of Check.
func (c *PgConformanceChecker) RuleNames() []string {
	rules := c.registry()
	names := make([]string, len(rules))
	for i, r := range rules {
		names[i] = r.name
	}
	return names
}

// Check evaluates all conformance rules for workspaceID and returns one
// ConformanceResult per rule. A non-nil error is a systemic failure: the
// database does not answer, ctx ends, or no rule can run. A rule that cannot
// run gets a result with Error set and Passed false; the others keep results.
func (c *PgConformanceChecker) Check(ctx context.Context, workspaceID string) ([]domainmap.ConformanceResult, error) {
	if err := c.pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("conformance checker: database unavailable: %w", err)
	}
	rules := c.registry()
	out := make([]domainmap.ConformanceResult, 0, len(rules))
	var lastErr error
	failed := 0
	for _, r := range rules {
		res, err := r.eval(ctx, workspaceID)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, fmt.Errorf("conformance checker: rule %s: %w", r.name, ctxErr)
			}
			slog.Error("conformance rule could not run", "rule", r.name, "workspace", workspaceID, "err", err)
			out = append(out, domainmap.ConformanceResult{Rule: r.name, Error: ruleErrorText(r.name, err)})
			failed, lastErr = failed+1, err
			continue
		}
		out = append(out, res)
	}
	if failed == len(rules) {
		return nil, fmt.Errorf("conformance checker: all %d rules failed, last: %w", failed, lastErr)
	}
	return out, nil
}

// ruleErrorText gives the caller the rule and the SQLSTATE of a failed rule.
// The raw driver text can hold row values, so only the log has it.
func ruleErrorText(rule string, err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Sprintf("rule %s could not run: database error SQLSTATE %s; the ukar-core log has the cause", rule, pgErr.Code)
	}
	return fmt.Sprintf("rule %s could not run; the ukar-core log has the cause", rule)
}

// ---------------------------------------------------------------------------
// Rule implementations
// ---------------------------------------------------------------------------

// checkR1ContractHasImplementor finds contracts whose interface_fqn has no
// corresponding implements relation in the workspace.
func (c *PgConformanceChecker) checkR1ContractHasImplementor(
	ctx context.Context, workspaceID string,
) (domainmap.ConformanceResult, error) {
	// Find every contract interface_fqn that lacks an implementor.
	const q = `
SELECT ct.interface_fqn
FROM dm_contracts ct
WHERE ct.workspace_id = $1
  AND NOT EXISTS (
      SELECT 1
      FROM dm_relations r
      WHERE r.workspace_id = $1
        AND r.kind          = 'implements'
        AND r.to_fqn        = ct.interface_fqn
  )`

	rows, err := c.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R1 query: %w", err)
	}
	defer rows.Close()

	var violations []domainmap.Violation
	for rows.Next() {
		var ifaceFQN string
		if err := rows.Scan(&ifaceFQN); err != nil {
			return domainmap.ConformanceResult{}, fmt.Errorf("R1 scan: %w", err)
		}
		violations = append(violations, domainmap.Violation{
			FQN:     ifaceFQN,
			Message: "contract interface has no implementor: " + ifaceFQN,
		})
	}
	if err := rows.Err(); err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R1 rows: %w", err)
	}

	return domainmap.ConformanceResult{
		Rule:       "contract-has-implementor",
		Passed:     len(violations) == 0,
		Violations: violations,
	}, nil
}

// checkR2DDDLayering finds import relations that cross from an inner (domain)
// layer to a forbidden outer layer (infra or app). The heuristic matches on
// path segments in the FQN strings.
func (c *PgConformanceChecker) checkR2DDDLayering(
	ctx context.Context, workspaceID string,
) (domainmap.ConformanceResult, error) {
	// Match import edges where domain code (from) imports infra or app code (to).
	const q = `
SELECT from_fqn, to_fqn
FROM dm_relations
WHERE workspace_id = $1
  AND kind         = 'imports'
  AND from_fqn LIKE '%/internal/domain%'
  AND (to_fqn LIKE '%/internal/infra%' OR to_fqn LIKE '%/internal/app%')`

	rows, err := c.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R2 query: %w", err)
	}
	defer rows.Close()

	var violations []domainmap.Violation
	for rows.Next() {
		var from, to string
		if err := rows.Scan(&from, &to); err != nil {
			return domainmap.ConformanceResult{}, fmt.Errorf("R2 scan: %w", err)
		}
		violations = append(violations, domainmap.Violation{
			FQN:     from,
			Message: "DDD layering violation: domain imports outer layer: " + from + " → " + to,
		})
	}
	if err := rows.Err(); err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R2 rows: %w", err)
	}

	return domainmap.ConformanceResult{
		Rule:       "ddd-layering",
		Passed:     len(violations) == 0,
		Violations: violations,
	}, nil
}

// checkR3OrphanEntity finds entities of kind func/method/type that have no
// associated relation on either end. These are candidates for dead code.
// Kinds 'struct', 'interface', 'package', 'var', and 'const' are excluded to
// reduce noise (they are commonly referenced by name only via type assertions
// or embeddings that may not be fully modelled in the graph).
// Entities sourced from .js/.ts/.mjs/.cjs files are excluded because the
// TypeScript extractor does not emit call/import relations, making every TS
// function a false-positive orphan.
func (c *PgConformanceChecker) checkR3OrphanEntity(
	ctx context.Context, workspaceID string,
) (domainmap.ConformanceResult, error) {
	const q = `
SELECT e.fqn
FROM dm_entities e
WHERE e.workspace_id = $1
  AND e.kind IN ('func', 'method', 'type')
  AND (e.file = '' OR e.file !~ '\.(js|ts|mjs|cjs)$')
  AND NOT EXISTS (
      SELECT 1
      FROM dm_relations r
      WHERE r.workspace_id = $1
        AND (r.from_fqn = e.fqn OR r.to_fqn = e.fqn)
  )
  AND NOT (
      e.kind = 'method' AND EXISTS (
          SELECT 1
          FROM dm_relations ir
          WHERE ir.workspace_id = $1
            AND ir.kind = 'implements'
            AND ir.from_fqn = regexp_replace(e.fqn, '\.[^.]+$', '')
      )
  )`

	rows, err := c.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R3 query: %w", err)
	}
	defer rows.Close()

	var violations []domainmap.Violation
	for rows.Next() {
		var fqn string
		if err := rows.Scan(&fqn); err != nil {
			return domainmap.ConformanceResult{}, fmt.Errorf("R3 scan: %w", err)
		}
		violations = append(violations, domainmap.Violation{
			FQN:     fqn,
			Message: "orphan entity with no relations (possible dead code): " + fqn,
		})
	}
	if err := rows.Err(); err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R3 rows: %w", err)
	}

	return domainmap.ConformanceResult{
		Rule:       "orphan-entity",
		Passed:     len(violations) == 0,
		Violations: violations,
	}, nil
}

// checkR5ConfigWithoutContext detects iac_config entries and iac_domains entries
// that have incomplete governance metadata (description/owner/justification = 'UNSET'
// or empty). This is a retroactive complement to CD-1019 (mandatory on new writes).
func (c *PgConformanceChecker) checkR5ConfigWithoutContext(
	ctx context.Context, workspaceID string,
) (domainmap.ConformanceResult, error) {
	var violations []domainmap.Violation

	// Sub-rule 5a: iac_config entries with any UNSET governance field.
	const qConfig = `
SELECT workspace_id || '/config:' || name || '/' || env AS fqn,
       name, env,
       CASE WHEN description   = 'UNSET' OR description   = '' THEN 'description'   ELSE '' END,
       CASE WHEN owner         = 'UNSET' OR owner         = '' THEN 'owner'         ELSE '' END,
       CASE WHEN justification = 'UNSET' OR justification = '' THEN 'justification' ELSE '' END
FROM iac_config
WHERE workspace_id = $1
  AND (description   = 'UNSET' OR description   = ''
    OR owner         = 'UNSET' OR owner         = ''
    OR justification = 'UNSET' OR justification = '')`

	rows, err := c.pool.Query(ctx, qConfig, workspaceID)
	if err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R5 config query: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var fqn, name, env, missingDesc, missingOwner, missingJust string
		if err := rows.Scan(&fqn, &name, &env, &missingDesc, &missingOwner, &missingJust); err != nil {
			return domainmap.ConformanceResult{}, fmt.Errorf("R5 config scan: %w", err)
		}
		missing := joinNonEmpty(missingDesc, missingOwner, missingJust)
		violations = append(violations, domainmap.Violation{
			FQN:     fqn,
			Message: "config '" + name + "' (" + env + ") sem contexto de governança: " + missing + " — execute iac_config-manage com esses campos",
		})
	}
	if err := rows.Err(); err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R5 config rows: %w", err)
	}

	// Sub-rule 5b: iac_domains entries with UNSET description or owner.
	const qDomain = `
SELECT workspace_id || '/domain:' || name AS fqn,
       name,
       CASE WHEN description = 'UNSET' OR description = '' THEN 'description' ELSE '' END,
       CASE WHEN owner       = 'UNSET' OR owner       = '' THEN 'owner'       ELSE '' END
FROM iac_domains
WHERE workspace_id = $1
  AND (description = 'UNSET' OR description = ''
    OR owner       = 'UNSET' OR owner       = '')`

	rows2, err := c.pool.Query(ctx, qDomain, workspaceID)
	if err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R5 domain query: %w", err)
	}
	defer rows2.Close()
	for rows2.Next() {
		var fqn, name, missingDesc, missingOwner string
		if err := rows2.Scan(&fqn, &name, &missingDesc, &missingOwner); err != nil {
			return domainmap.ConformanceResult{}, fmt.Errorf("R5 domain scan: %w", err)
		}
		missing := joinNonEmpty(missingDesc, missingOwner)
		violations = append(violations, domainmap.Violation{
			FQN:     fqn,
			Message: "domain '" + name + "' sem contexto de governança: " + missing + " — execute iac_domain-init com esses campos",
		})
	}
	if err := rows2.Err(); err != nil {
		return domainmap.ConformanceResult{}, fmt.Errorf("R5 domain rows: %w", err)
	}

	return domainmap.ConformanceResult{
		Rule:       "config-without-context",
		Passed:     len(violations) == 0,
		Violations: violations,
	}, nil
}

// joinNonEmpty concatenates non-empty strings with ", ".
func joinNonEmpty(parts ...string) string {
	var out string
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += ", "
		}
		out += p
	}
	return out
}
