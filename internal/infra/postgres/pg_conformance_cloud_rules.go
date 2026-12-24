package postgres

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// This file holds the cloud and IaC rules R4 and R5 of PgConformanceChecker.
// A manifest payload is free JSON: each query reads an array only when the
// value is a JSON array, and an element only when it has the expected shape.

// checkR4UnregisteredCloudObject scans deploy_manifests payloads for env vars,
// secrets, services, and subscriptions that have no corresponding entry in the
// IaC registry (iac_config or iac_domains). This is a retroactive complement to
// the write-time gate introduced in CD-1020.
func (c *PgConformanceChecker) checkR4UnregisteredCloudObject(
	ctx context.Context, workspaceID string,
) (domainmap.ConformanceResult, error) {
	var violations []domainmap.Violation

	// Sub-rule: env vars (Secret is not true) without iac_config entry.
	const qEnvVar = `
SELECT dm.service || '/' || dm.env || '/env:' || (ev->>'Key') AS fqn,
       ev->>'Key' AS key_name,
       dm.env
FROM deploy_manifests dm
CROSS JOIN jsonb_array_elements(
    CASE WHEN jsonb_typeof(dm.payload->'EnvVars') = 'array'
         THEN dm.payload->'EnvVars' ELSE '[]'::jsonb END) ev
WHERE dm.workspace_id = $1
  AND jsonb_typeof(ev) = 'object'
  AND ev->>'Key' IS NOT NULL
  AND (ev->'Secret') IS DISTINCT FROM 'true'::jsonb
  AND NOT EXISTS (
      SELECT 1 FROM iac_config ic
      WHERE ic.workspace_id = $1
        AND ic.name = ev->>'Key'
        AND ic.env  = dm.env
  )`

	vs, err := c.collectKeyViolations(ctx, qEnvVar, workspaceID, "env-var",
		func(key, env string) string {
			return "env var '" + key + "' em " + env + " não tem entrada no IaC registry — execute iac_config-upsert"
		})
	if err != nil {
		return domainmap.ConformanceResult{}, err
	}
	violations = append(violations, vs...)

	// Sub-rule: secrets without iac_config entry with secret=true.
	const qSecret = `
SELECT dm.service || '/' || dm.env || '/secret:' || (ev->>'Key') AS fqn,
       ev->>'Key' AS key_name,
       dm.env
FROM deploy_manifests dm
CROSS JOIN jsonb_array_elements(
    CASE WHEN jsonb_typeof(dm.payload->'EnvVars') = 'array'
         THEN dm.payload->'EnvVars' ELSE '[]'::jsonb END) ev
WHERE dm.workspace_id = $1
  AND jsonb_typeof(ev) = 'object'
  AND ev->>'Key' IS NOT NULL
  AND (ev->'Secret') = 'true'::jsonb
  AND NOT EXISTS (
      SELECT 1 FROM iac_config ic
      WHERE ic.workspace_id = $1
        AND ic.name   = ev->>'Key'
        AND ic.env    = dm.env
        AND ic.secret = true
  )`

	vs, err = c.collectKeyViolations(ctx, qSecret, workspaceID, "secret",
		func(key, env string) string {
			return "secret '" + key + "' em " + env + " não tem iac_config com secret=true — execute iac_config-upsert com secret=true"
		})
	if err != nil {
		return domainmap.ConformanceResult{}, err
	}
	violations = append(violations, vs...)

	// Sub-rule: services without iac_domains entry.
	const qService = `
SELECT dm.service || '/' || dm.env || '/service:' || (svc->>'Name') AS fqn,
       svc->>'Name' AS svc_name
FROM deploy_manifests dm
CROSS JOIN jsonb_array_elements(
    CASE WHEN jsonb_typeof(dm.payload->'Services') = 'array'
         THEN dm.payload->'Services' ELSE '[]'::jsonb END) svc
WHERE dm.workspace_id = $1
  AND jsonb_typeof(svc) = 'object'
  AND svc->>'Name' IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM iac_domains id
      WHERE id.workspace_id = $1
        AND id.name = svc->>'Name'
  )`

	vs, err = c.collectNameViolations(ctx, qService, workspaceID, "service",
		func(name string) string {
			return "service '" + name + "' não tem domain registration — execute iac_domain-init"
		})
	if err != nil {
		return domainmap.ConformanceResult{}, err
	}
	violations = append(violations, vs...)

	// Sub-rule: subscriptions without iac_domains entry.
	const qSub = `
SELECT dm.service || '/' || dm.env || '/sub:' || sub_name AS fqn,
       sub_name
FROM deploy_manifests dm
CROSS JOIN jsonb_array_elements_text(
    CASE WHEN jsonb_typeof(dm.payload->'Subscriptions') = 'array'
         THEN dm.payload->'Subscriptions' ELSE '[]'::jsonb END) sub_name
WHERE dm.workspace_id = $1
  AND sub_name IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM iac_domains id
      WHERE id.workspace_id = $1
        AND id.name = sub_name
  )`

	vs, err = c.collectNameViolations(ctx, qSub, workspaceID, "sub",
		func(name string) string {
			return "subscription '" + name + "' não tem domain registration — execute iac_domain-init"
		})
	if err != nil {
		return domainmap.ConformanceResult{}, err
	}
	violations = append(violations, vs...)

	return domainmap.ConformanceResult{
		Rule:       "unregistered-cloud-object",
		Passed:     len(violations) == 0,
		Violations: violations,
	}, nil
}

// collectKeyViolations runs a query that returns (fqn, key, env) rows and
// builds one violation per row. step names the sub-rule in a wrapped error.
func (c *PgConformanceChecker) collectKeyViolations(
	ctx context.Context, q, workspaceID, step string, msg func(key, env string) string,
) ([]domainmap.Violation, error) {
	rows, err := c.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("R4 %s query: %w", step, err)
	}
	defer rows.Close()
	var out []domainmap.Violation
	for rows.Next() {
		var fqn, key, env string
		if err := rows.Scan(&fqn, &key, &env); err != nil {
			return nil, fmt.Errorf("R4 %s scan: %w", step, err)
		}
		out = append(out, domainmap.Violation{FQN: fqn, Message: msg(key, env)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("R4 %s rows: %w", step, err)
	}
	return out, nil
}

// collectNameViolations runs a query that returns (fqn, name) rows and builds
// one violation per row. step names the sub-rule in a wrapped error.
func (c *PgConformanceChecker) collectNameViolations(
	ctx context.Context, q, workspaceID, step string, msg func(name string) string,
) ([]domainmap.Violation, error) {
	rows, err := c.pool.Query(ctx, q, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("R4 %s query: %w", step, err)
	}
	defer rows.Close()
	var out []domainmap.Violation
	for rows.Next() {
		var fqn, name string
		if err := rows.Scan(&fqn, &name); err != nil {
			return nil, fmt.Errorf("R4 %s scan: %w", step, err)
		}
		out = append(out, domainmap.Violation{FQN: fqn, Message: msg(name)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("R4 %s rows: %w", step, err)
	}
	return out, nil
}
