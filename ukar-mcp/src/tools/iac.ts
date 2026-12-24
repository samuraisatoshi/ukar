/**
 * IaC MCP tool definitions — forwards POST /tools/iac.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/iac.go. Zero
 * business logic: each handler is a thin callTool forward. Secret config
 * values are masked by the core; this layer never sees or stores them.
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

// Deployment environment enum, mirrors iac.ConfigEnv.
// Deployment environment — accepts any non-empty string so workspaces can use
// custom envs (hml, qa, sandbox-xyz, etc.). Well-known values: dev, qa, hml, staging, prod.
const envSchema = z.string().min(1);

// Resource mirrors iac.Resource (kind, name, attrs).
const resourceSchema = z.object({
  kind: z.string(),
  name: z.string(),
  attrs: z.record(z.string(), z.string()).optional(),
});

// IaCDomain (used as `desired` in domain-plan), mirrors iac.IaCDomain.
const domainSchema = z.object({
  name: z.string(),
  status: z.string().optional(),
  depends_on: z.array(z.string()).optional(),
  resources: z.array(resourceSchema).optional(),
});

/** Registers all iac.* tools on `server`. */
export function registerIaCTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // --- Config ---
  server.registerTool(
    "iac.config-upsert",
    {
      description:
        "Create or update a config key for an environment. Secret values are " +
        "stored masked by the core.",
      inputSchema: {
        name: z.string(),
        env: envSchema,
        value: z.string().optional(),
        secret: z.boolean().optional(),
      },
    },
    fwd("iac.config-upsert"),
  );
  server.registerTool(
    "iac.config-matrix",
    {
      description: "Return the config key×environment matrix for the given envs.",
      inputSchema: { envs: z.array(envSchema) },
    },
    fwd("iac.config-matrix"),
  );
  server.registerTool(
    "iac.config-parity",
    {
      description:
        "Report cross-environment parity gaps (missing/divergent keys) across " +
        "the given envs. Secret keys compare presence only.",
      inputSchema: { envs: z.array(envSchema) },
    },
    fwd("iac.config-parity"),
  );
  server.registerTool(
    "iac.config-promote",
    {
      description: "Copy a config key from one environment to another.",
      inputSchema: { name: z.string(), from: envSchema, to: envSchema },
    },
    fwd("iac.config-promote"),
  );
  server.registerTool(
    "iac.config-preflight",
    {
      description: "List config problems for an environment before applying.",
      inputSchema: { env: envSchema },
    },
    fwd("iac.config-preflight"),
  );
  server.registerTool(
    "iac.config-manage",
    {
      description:
        "Deep-module config governance (replaces the deprecated config-upsert/" +
        "promote/parity/preflight). action=upsert requires description, owner and " +
        "justification. The server returns 422 when any is absent or UNSET. " +
        "The action registers the key with real governance, so deploy_manifest-add-env-var " +
        "accepts it. Other actions: promote (name+from+to), parity (envs), " +
        "preflight (env). Secret values are stored masked by the core.",
      inputSchema: {
        action: z.enum(["upsert", "promote", "parity", "preflight"]),
        name: z.string().optional(),
        env: envSchema.optional(),
        value: z.string().optional(),
        secret: z.boolean().optional(),
        from: envSchema.optional(),
        to: envSchema.optional(),
        envs: z.array(envSchema).optional(),
        description: z.string().optional(),
        owner: z.string().optional(),
        justification: z.string().optional(),
        catalog_service: z.string().optional(),
      },
    },
    fwd("iac.config-manage"),
  );

  // --- Seed (materialise ConfigKey values into the cloud secret/parameter store) ---
  server.registerTool(
    "iac.secret-seed",
    {
      description:
        "Lists ConfigKeys{secret:true} for env. It creates an EMPTY Secret " +
        "Manager secret for each (name only — never a version/payload). " +
        "The core never reads or stores secret values. It is create-only — it never " +
        "overwrites an existing secret. created:N means the empty shells now " +
        "exist, NOT that they hold a usable value. The actual value still " +
        "needs to be added through a separate step (the human pass+GnuPG " +
        "vault flow). A container that reads an empty secret fails at startup. " +
        "project is the caller-supplied GCP project ID (not derived from " +
        "workspace_id). dry_run defaults to false: omit it to execute for " +
        "real; pass dry_run=true to preview without creating anything.",
      inputSchema: {
        env: envSchema,
        project: z.string(),
        dry_run: z.boolean().optional(),
      },
    },
    fwd("iac.secret-seed"),
  );
  server.registerTool(
    "iac.param-seed",
    {
      description:
        "Lists ConfigKeys{secret:false, value present} for env. It seeds each " +
        "into GCP Parameter Manager WITH the ConfigKey's actual value. Unlike " +
        "iac.secret-seed, the resulting parameter is immediately usable. " +
        "It is create-only — it never overwrites an existing parameter. Declaring " +
        "that a service depends on the resulting parameter is a separate step " +
        "(see deploy.manifest-add-param). project is the caller-supplied GCP " +
        "project ID (not derived from workspace_id). dry_run defaults to " +
        "false: omit it to execute for real; pass dry_run=true to preview " +
        "without creating anything.",
      inputSchema: {
        env: envSchema,
        project: z.string(),
        dry_run: z.boolean().optional(),
      },
    },
    fwd("iac.param-seed"),
  );

  // --- Domain ---
  server.registerTool(
    "iac.domain-init",
    {
      description: "Create an IaC domain with its dependencies and resources.",
      inputSchema: {
        name: z.string(),
        depends_on: z.array(z.string()).optional(),
        resources: z.array(resourceSchema).optional(),
      },
    },
    fwd("iac.domain-init"),
  );
  server.registerTool(
    "iac.domain-list",
    { description: "List all IaC domains.", inputSchema: {} },
    fwd("iac.domain-list"),
  );
  server.registerTool(
    "iac.domain-get",
    {
      description: "Get a single IaC domain by name.",
      inputSchema: { name: z.string() },
    },
    fwd("iac.domain-get"),
  );
  server.registerTool(
    "iac.domain-plan",
    {
      description:
        "Diff the stored domain against a desired state, returning adds/" +
        "changes/deletes plus a bill of materials.",
      inputSchema: { name: z.string(), desired: domainSchema },
    },
    fwd("iac.domain-plan"),
  );
  server.registerTool(
    "iac.domain-dependency-order",
    {
      description:
        "Return all domains in topological apply order; errors on a cycle.",
      inputSchema: {},
    },
    fwd("iac.domain-dependency-order"),
  );

  // --- Drift ---
  server.registerTool(
    "iac.drift-detect",
    {
      description:
        "Observe live infrastructure and report drift vs the desired state. " +
        "Fails fast when the cloud inspector is unavailable.",
      inputSchema: { name: z.string() },
    },
    fwd("iac.drift-detect"),
  );
  server.registerTool(
    "iac.drift-latest",
    {
      description: "Return the most recent drift report for a domain.",
      inputSchema: { name: z.string() },
    },
    fwd("iac.drift-latest"),
  );

  // --- Apply lifecycle ---
  server.registerTool(
    "iac.apply",
    {
      description: "Transition a domain to applied (FSM-guarded).",
      inputSchema: { name: z.string() },
    },
    fwd("iac.apply"),
  );
  server.registerTool(
    "iac.mark-drifted",
    {
      description: "Mark an applied domain as drifted when its latest report is dirty.",
      inputSchema: { name: z.string() },
    },
    fwd("iac.mark-drifted"),
  );
  server.registerTool(
    "iac.fail",
    {
      description: "Transition a domain to failed (FSM-guarded).",
      inputSchema: { name: z.string() },
    },
    fwd("iac.fail"),
  );

  // --- Viz (return { mermaid }) ---
  server.registerTool(
    "iac.viz-topology",
    {
      description: "Mermaid graph of all domains and their dependencies.",
      inputSchema: {},
    },
    fwd("iac.viz-topology"),
  );
  server.registerTool(
    "iac.viz-config-graph",
    {
      description: "Mermaid graph of config keys grouped by environment.",
      inputSchema: { envs: z.array(envSchema) },
    },
    fwd("iac.viz-config-graph"),
  );
  server.registerTool(
    "iac.viz-parity-matrix",
    {
      description: "Mermaid parity matrix of config keys across environments.",
      inputSchema: { envs: z.array(envSchema) },
    },
    fwd("iac.viz-parity-matrix"),
  );
  server.registerTool(
    "iac.viz-drift-dashboard",
    {
      description: "Mermaid dashboard of the latest drift for a domain.",
      inputSchema: { name: z.string() },
    },
    fwd("iac.viz-drift-dashboard"),
  );
  server.registerTool(
    "iac.state-bootstrap",
    {
      description:
        "Generate and write a Terraform backend config (backend.tf) for GCS or AzureRM remote state. " +
        "Returns {bootstrapped, path, detail}.",
      inputSchema: {
        workspace_dir: z.string().describe("Absolute workspace directory; backend.tf is written to <workspace_dir>/terraform/."),
        backend: z.enum(["gcs", "azurerm"]).describe("Remote backend type."),
        bucket: z.string().optional().describe("GCS bucket name (gcs only, default: tf-state)."),
        prefix: z.string().optional().describe("GCS prefix (gcs only, default: terraform/state)."),
        container: z.string().optional().describe("Azure blob container (azurerm only, default: tfstate)."),
        resource_group: z.string().optional().describe("Azure resource group (azurerm only, default: tf-state-rg)."),
        storage_account: z.string().optional().describe("Azure storage account (azurerm only, default: tfstatestorage)."),
      },
    },
    fwd("iac.state-bootstrap"),
  );
  server.registerTool(
    "iac.fence-audit",
    {
      description:
        "Classify .tf files by domain module (directory) and detect resource-type ownership overlaps " +
        "across modules. Returns {domains:[{name, files:[], overlaps:[]}]}.",
      inputSchema: {
        workspace_dir: z.string().describe("Absolute workspace directory containing Terraform files."),
      },
    },
    fwd("iac.fence-audit"),
  );
  server.registerTool(
    "iac.mutable-fields-audit",
    {
      description:
        "Cross-check lifecycle.ignore_changes fields against # mutable_fields: annotations in .tf files. " +
        "Reports fields in ignore_changes that lack a matching annotation. " +
        "Returns {violations:[{resource, field, detail}]}.",
      inputSchema: {
        workspace_dir: z.string().describe("Absolute workspace directory containing Terraform files."),
      },
    },
    fwd("iac.mutable-fields-audit"),
  );
  // --- Extra viz ---
  server.registerTool(
    "iac.viz-consumer-map",
    {
      description: "Mermaid flowchart of cross-domain service→resource ownership from .tf files. Returns {mermaid}.",
      inputSchema: { workspace_dir: z.string() },
    },
    fwd("iac.viz-consumer-map"),
  );
  server.registerTool(
    "iac.viz-publish-all",
    {
      description:
        "Fan-out: write 5 Mermaid markdown files (topology, config-graph, parity-matrix, drift-dashboard, consumer-map). " +
        "Returns {published:[relative paths]}.",
      inputSchema: {
        workspace_dir: z.string(),
        output_dir: z.string().optional().describe("Output directory (default: <workspace_dir>/docs/iac-viz/)."),
      },
    },
    fwd("iac.viz-publish-all"),
  );

  // --- Config schema governance ---
  server.registerTool(
    "iac.config-schema-init",
    {
      description: "Initialise a schema governance JSON file for an IaC domain. Returns {ok, path}.",
      inputSchema: {
        domain: z.string(),
        workspace_dir: z.string(),
        keys: z.array(z.string()).optional().describe("Seed key names for the schema."),
      },
    },
    fwd("iac.config-schema-init"),
  );
  server.registerTool(
    "iac.config-schema-sync",
    {
      description:
        "Validate a runtime config map against the domain schema. " +
        "Reports missing required keys and unknown keys. Returns {ok, path, issues:[]}.",
      inputSchema: {
        domain: z.string(),
        workspace_dir: z.string(),
        config: z.record(z.string(), z.string()).optional().describe("Runtime config key→value map to validate."),
      },
    },
    fwd("iac.config-schema-sync"),
  );
  server.registerTool(
    "iac.config-dependency-map",
    {
      description: "Mermaid graph of config keys for a domain (required keys marked *, mutable keys ~). Returns {mermaid}.",
      inputSchema: { domain: z.string(), workspace_dir: z.string() },
    },
    fwd("iac.config-dependency-map"),
  );

  // --- ADO pipeline generation ---
  server.registerTool(
    "iac.pipeline-generate-ado",
    {
      description:
        "Generate an Azure DevOps pipeline YAML (plan + apply stages) from IaC domain structure. " +
        "Auto-detects Terraform domain subdirectories. Writes the file and returns {pipeline_yaml, path}.",
      inputSchema: {
        workspace_dir: z.string().describe("Absolute workspace root containing terraform/ subdirectory."),
        domains: z.array(z.string()).optional().describe("IaC domain names to include (auto-detected if omitted)."),
        branch: z.string().optional().describe("Trigger branch (default: main)."),
        pool: z.string().optional().describe("Agent pool vmImage (default: ubuntu-latest)."),
        terraform_version: z.string().optional().describe("Terraform version (default: 1.7.0)."),
        output_file: z.string().optional().describe("Output filename (default: azure-pipelines-iac.yml)."),
      },
    },
    fwd("iac.pipeline-generate-ado"),
  );

  // --- Workspace CRUD ---
  server.registerTool(
    "iac.workspace-new",
    {
      description: "Create a new named IaC workspace directory under workspace_root. Returns {name, created_at}.",
      inputSchema: {
        workspace_root: z.string().describe("Absolute root directory for IaC workspaces."),
        name: z.string().describe("New workspace name (becomes a subdirectory)."),
      },
    },
    fwd("iac.workspace-new"),
  );
  server.registerTool(
    "iac.workspace-list",
    {
      description: "List all IaC workspaces under workspace_root. Returns {workspaces:[{name, created_at, active}]}.",
      inputSchema: { workspace_root: z.string() },
    },
    fwd("iac.workspace-list"),
  );
  server.registerTool(
    "iac.workspace-select",
    {
      description: "Set the active IaC workspace. Returns {selected:true, name}.",
      inputSchema: {
        workspace_root: z.string(),
        name: z.string().describe("Workspace to activate."),
      },
    },
    fwd("iac.workspace-select"),
  );
  server.registerTool(
    "iac.workspace-delete",
    {
      description: "Delete an IaC workspace directory and its contents. Returns {deleted:true, name}.",
      inputSchema: {
        workspace_root: z.string(),
        name: z.string().describe("Workspace to delete."),
      },
    },
    fwd("iac.workspace-delete"),
  );
}

/** Total number of iac tools registered by registerIaCTools. */
// Bumped 33->35: +2 for iac.secret-seed/iac.param-seed (CD-IAC-SECRET-PARAM-SEED-MCP-MISSING) —
// both existed as real Go HTTP routes but had never been exposed as MCP tools.
export const IAC_TOOL_COUNT = 35;
