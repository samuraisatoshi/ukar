/**
 * ICG MCP tool definitions — forwards POST /tools/icg.* to ukar-core.
 * Infrastructure Constraint Graph: type/entity/relation/edge/policy/compliance/codegen.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/icg/handler*.go.
 * Zero business logic: each handler is a thin callTool forward.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

// Bumped 42->44 (CD-ORACLE-STALE-BACKLOG-CLEANUP-T07): +1 for the newly-wired
// icg.entity-refresh-status, +1 further pre-existing drift this literal had
// already accumulated (this file had zero test coverage before, so nothing
// caught it) — absorbed into the one correct number rather than left red.
export const ICG_TOOL_COUNT = 47;

/** Registers all icg.* tools on `server`. */
export function registerICGTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(name, { description, inputSchema }, fwd(name));
  };

  // ─── W0: Discovery (EP-112) ───────────────────────────────────────────────

  tool(
    "icg.import-from-state",
    "Discover ICG entities from a structured infrastructure source (Terraform state or GCP Cloud Asset Inventory export) and reconcile them into the graph. Prefer this over per-type API listing. dry_run returns the new/updated/unchanged diff without persisting.",
    {
      source: z.enum(["terraform", "cai"]),
      path: z.string(),
      env: z.string(),
      dry_run: z.boolean().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.discover",
    "Discover live cloud resources (GCP: Cloud Run/SQL/GCS/SA/Pub-Sub) and reconcile them into the ICG graph. project is resolved from the graph when omitted. dry_run returns the new/updated/unchanged diff without persisting.",
    {
      provider: z.enum(["gcp"]).optional(),
      project: z.string().optional(),
      env: z.string(),
      types: z.array(z.string()).optional(),
      dry_run: z.boolean().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.entity-history",
    "Return the immutable audit trail (created/updated events with before/after and actor) for an ICG entity, newest first. Optional limit and since (RFC3339) filters.",
    {
      entity_id: z.string(),
      limit: z.number().int().optional(),
      since: z.string().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.edge-history",
    "Return the immutable audit trail for an ICG edge, newest first. Optional limit and since (RFC3339) filters.",
    {
      edge_id: z.string(),
      limit: z.number().int().optional(),
      since: z.string().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.lifecycle-next",
    "Wizard decision engine. It takes the ICG graph state for an env (declared entities, edges, gate) plus optional intent and drift facts. It returns the prescribed NEXT step of the declare-first infra journey (step/intent/description/tool/args/blocked/blockers/checklist/guide_ref/done). Call repeatedly to be driven step-by-step — this is the entry point to provision/onboard/audit infra, not gcp-*/terraform-* directly. Feed drift_missing_in_gcp / drift_undeclared_in_graph back after running icg.test-drift.",
    {
      env: z.string(),
      intent: z.enum(["provision", "onboard", "audit"]).optional(),
      drift_missing_in_gcp: z.number().int().optional(),
      drift_undeclared_in_graph: z.number().int().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.env-workspace-link",
    "Register which workspace's git repo an ICG env's backup/snapshot commits should land in (CD-ICG-ENV-WORKSPACE-MAP). Required before icg.snapshot-export/icg.snapshot-restore can resolve a destination — ICG entities/edges/policies/templates have no workspace_id of their own, only env, so this mapping is the missing link.",
    {
      env: z.string(),
      workspace_id: z.string(),
    },
  );
  tool(
    "icg.snapshot-export",
    "Export the full ICG state of env to .icg-snapshots/<env>.json inside the mapped workspace's own repo (icg.env-workspace-link). The state has the declared entities/edges plus every global catalog (types/policies/templates). The catalogs are duplicated into the file, so the file is self-contained. Then commit+push the file to a dedicated branch (icg-snapshots/<env>), never the workspace's own dev branch. Returns {path, branch, commit_sha}. Requires icg.env-workspace-link to have been called for this env first.",
    {
      env: z.string(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.snapshot-restore",
    "Re-materialize the most recently exported snapshot of env (icg.snapshot-export) from its dedicated git branch into the live ICG store. It restores these in dependency order: entity types, relation types, policies, templates, entities, edges, assessments, gates. It aborts on the first hard failure and never partially applies. Every write is idempotent (safe to re-run). dry_run=true reports the entity diff (new/updated/unchanged) without writing anything.",
    {
      env: z.string(),
      dry_run: z.boolean().optional(),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.resolve-config",
    "Derive config values for an env FROM the ICG graph outputs (declare-first, EP-115 W4) instead of hand-typing them into manifests. Returns {resolved: {KEY: value}, unresolved: [KEY,...]} using the well-known value-source catalog (e.g. VPC_CONNECTOR←vpc_connector.name, CLOUD_NAT_IP←nat.address, REDIS_HOST←redis.host). Unresolved keys mean no source resource is declared in the graph — the signal to declare it before deploy, never to hand-type the value.",
    {
      env: z.string(),
      workspace_id: z.string().optional(),
    },
  );

  // ─── W1: Graph core ───────────────────────────────────────────────────────

  tool("icg.type-register", "Register an entity type in the ICG schema.", {
    id: z.string(),
    label: z.string(),
    parent_types: z.array(z.string()).optional(),
    metadata_schema: z.record(z.string(), z.unknown()).optional(),
  });
  tool("icg.type-list", "List all registered entity types.", {});
  tool("icg.relation-register", "Register a directed relation type between entity types.", {
    id: z.string(),
    label: z.string(),
    from_types: z.array(z.string()).optional(),
    to_types: z.array(z.string()).optional(),
    cardinality: z.string().optional(),
  });
  tool("icg.relation-list", "List all registered relation types.", {});
  tool("icg.entity-register", "Register a new entity instance in the ICG.", {
    id: z.string(),
    type_id: z.string(),
    env: z.string(),
    name: z.string(),
    parent_id: z.string().optional(),
    metadata: z.record(z.string(), z.unknown()).optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.entity-get", "Get an entity by ID.", {
    id: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.entity-update", "Update an entity's name, parent, or metadata.", {
    id: z.string(),
    name: z.string().optional(),
    parent_id: z.string().optional(),
    metadata: z.record(z.string(), z.unknown()).optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.entity-list", "List entities filtered by env, type, or compliance status.", {
    env: z.string().optional(),
    type_id: z.string().optional(),
    compliance_status: z.string().optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.edge-link", "Link two entities with a directed, typed edge.", {
    id: z.string(),
    from_id: z.string(),
    to_id: z.string(),
    relation_type: z.string(),
    metadata: z.record(z.string(), z.unknown()).optional(),
    workspace_id: z.string().optional(),
  });
  // ─── Graph corrections (CD-ICG-MCP-CORRECTION-SURFACE) ─────────────────────
  tool(
    "icg.entity-delete",
    "Remove an entity from the ICG graph. This changes the graph record only; the real cloud resource is never touched. " +
      "A reason is required and is recorded with who and when. Without cascade it refuses while the entity still has edges " +
      "or children, and it names them. With cascade=true it removes the entity together with its edges. " +
      "It also detaches its children and returns everything it removed. Returns {entity_id, edges_removed, children_detached}.",
    {
      id: z.string(),
      reason: z.string().describe("Why the entity is removed; recorded in its history."),
      cascade: z.boolean().optional().describe("Also remove its edges and detach its children. Default false: refuse while links remain."),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.edge-unlink",
    "Remove one edge from the ICG graph. This changes the graph record only; the real cloud resource is never touched. " +
      "A reason is required and is recorded with who and when; the edge's history stays readable with icg.edge-history. " +
      "Returns the removed edge {id, from_id, to_id, relation_type}.",
    {
      id: z.string().describe("The edge id."),
      reason: z.string().describe("Why the edge is removed; recorded in its history."),
      workspace_id: z.string().optional(),
    },
  );
  tool(
    "icg.entity-retype",
    "Change an entity's type by replacement. This changes the graph record only; the real cloud resource is never touched. " +
      "The entity gets a new id that carries the new type. Its edges (ids kept) and its children move to the new entity in one transaction. " +
      "The old entity is removed. A reason is required. The two records point at each other in their history. " +
      "new_id may be omitted when the id is shaped env:type:name, otherwise pass it. Refused, changing nothing, when the " +
      "type is unknown, the new id exists, or a relation would not allow the new type. " +
      "Returns {old_id, new_id, type_id, edges_moved, children_moved}.",
    {
      id: z.string(),
      type_id: z.string().describe("The new type."),
      new_id: z.string().optional().describe("The new id; only needed when the current id is not shaped env:type:name."),
      reason: z.string().describe("Why the type is changed; recorded in both records' history."),
      workspace_id: z.string().optional(),
    },
  );
  tool("icg.graph-view", "Return the full entity+edge graph for an environment.", {
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.gate-check", "Check whether all ICG gates pass for an environment.", {
    env: z.string(),
    override_reason: z.string().optional(),
    workspace_id: z.string().optional(),
  });
  tool(
    "icg.derive-consumers",
    "Populate the infra graph from what the workspace's manifests ALREADY declare. " +
      "A service that references a secret becomes a `uses` edge to the entity of that secret. " +
      "An env var whose key exists in the parameter registry becomes a `uses` edge to a config_param entity. " +
      "This is what makes the preflight's shared-resource checks operate on real data instead of asking " +
      "for manual per-service declaration. Idempotent (ids are natural keys, upserted): re-running " +
      "yields the same graph. A masked secret reference (***) is reported as a finding and NEVER " +
      "becomes an entity. The manifest lost the secret name. Fix it at the source. An " +
      "entity that already exists is left untouched, so a resource seen by cloud discovery is never " +
      "downgraded to 'declared by manifest'. Reads manifests and the registry, writes only to the " +
      "graph — never to cloud, and never a secret VALUE (only the reference). Returns " +
      "{env, services, entities, edges, findings}.",
    {
      env: z.string().describe("Environment whose manifests are read (dev, qa, staging, prod)."),
      workspace_id: z
        .string()
        .optional()
        .describe("Workspace owning the manifests; defaults to the request's workspace."),
    },
  );

  // ─── W2: Policy & compliance ──────────────────────────────────────────────

  tool("icg.policy-add", "Add a governance policy rule to the ICG.", {
    id: z.string(),
    domain: z.string(),
    severity: z.string(),
    rule: z.record(z.string(), z.unknown()),
    description: z.string().optional(),
  });
  tool("icg.policy-list", "List policies, optionally filtered by domain, severity, or active state.", {
    domain: z.string().optional(),
    severity: z.string().optional(),
    active_only: z.boolean().optional(),
  });
  tool("icg.policy-deactivate", "Deactivate a policy by ID.", {
    id: z.string(),
  });
  tool("icg.compliance-eval", "Evaluate compliance for a single entity against active policies.", {
    env: z.string(),
    entity_id: z.string().optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.compliance-report", "Generate a grouped compliance report for an environment.", {
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.diff", "Diff the ICG graph between two environments.", {
    env_a: z.string(),
    env_b: z.string(),
    workspace_id: z.string().optional(),
  });

  // ─── W3: Assessment & tests ───────────────────────────────────────────────

  tool("icg.assess-schedule", "Schedule a periodic compliance assessment for an environment.", {
    env: z.string(),
    interval_minutes: z.number().int(),
    workspace_id: z.string().optional(),
  });
  tool("icg.assess-status", "Get the current assessment schedule and last-run status.", {
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.gate-list", "List all ICG gate definitions.", {
    workspace_id: z.string().optional(),
  });
  tool("icg.test-graph", "Run structural graph tests for an environment.", {
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.test-generated", "Run tests against generated artefacts for an environment.", {
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.test-drift", "Detect configuration drift between ICG and live cloud infra.", {
    env: z.string(),
    types: z.array(z.string()).optional(),
    workspace_id: z.string().optional(),
  });
  tool(
    "icg.test-policy",
    "Test a policy against a fixture. Set fixture_name='*' to run all saved fixtures.",
    {
      policy_id: z.string(),
      fixture: z.record(z.string(), z.unknown()).optional(),
      fixture_name: z.string().optional(),
    },
  );
  tool("icg.fixture-save", "Save a named policy test fixture for regression testing.", {
    name: z.string(),
    policy_tested: z.string(),
    expected_result: z.enum(["pass", "fail"]),
    fixture: z.record(z.string(), z.unknown()),
  });
  tool("icg.fixture-list", "List all saved policy test fixtures.", {});

  // ─── W4: Codegen ──────────────────────────────────────────────────────────

  tool("icg.template-register", "Register a Go template for an entity type.", {
    entity_type: z.string(),
    template_body: z.string(),
    description: z.string().optional(),
  });
  tool("icg.template-render", "Render a template for all entities of a type in an environment.", {
    entity_type: z.string(),
    env: z.string(),
    workspace_id: z.string().optional(),
  });
  tool("icg.template-list", "List all registered codegen templates.", {});
  tool("icg.codegen-preview", "Preview generated artefacts without writing to disk.", {
    env: z.string(),
    types: z.array(z.string()).optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.codegen-compile", "Compile and write generated artefacts to disk.", {
    env: z.string(),
    types: z.array(z.string()).optional(),
    output_dir: z.string().optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.plan", "Run a codegen plan (dry-run apply) for an environment.", {
    env: z.string(),
    force_destroy: z.boolean().optional(),
    timeout_sec: z.number().int().optional(),
    workspace_id: z.string().optional(),
  });
  tool("icg.deploy-script-gen", "Generate a deploy script from compiled ICG artefacts.", {
    env: z.string(),
    output_format: z.string().optional(),
    workspace_id: z.string().optional(),
  });
  tool(
    "icg.entity-refresh-status",
    "Collect LIVE status for one entity with `gcloud run services describe` (Cloud Run PoC, CD-ICG-LIVE-STATUS-COLLECT). Write it to the entity's Metadata._observed with an _observed_at RFC3339 timestamp. Secret-guard and audit trail apply automatically through the normal UpdateEntity path. v1 scope: on-demand snapshot of one entity only. It does NOT diff the observed state against the declared (Terraform) state. A diff is a possible future iteration, not current behavior. Returns the updated entity.",
    {
      entity_id: z.string(),
      workspace_id: z.string().optional(),
    },
  );
}

