/**
 * Deploy MCP tool definitions — forwards POST /tools/deploy.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/deploy.go and
 * deploy_manifest.go. Zero business logic: each handler is a thin callTool
 * forward. Secret env-var values are masked by the core before any response.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";
import { MANIFEST_PATCH_DESCRIPTION, MANIFEST_PATCH_OPS } from "./deploy_manifest_patch.js";
import { MANIFEST_RETIRE_DESCRIPTION } from "./deploy_manifest_retire.js";

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

// Service+env identify a manifest; reused by most manifest tools.
const svcEnv = { service: z.string(), env: z.string() };

/** Registers all deploy.* tools on `server`. */
export function registerDeployTools(server: McpServer, client: CoreClient): void {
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

  // --- Manifest core ---
  tool(
    "deploy.manifest-save",
    "Validate and persist a deployment manifest. The tool answers HTTP 422 when a secret env var holds the mask ***. The tool manifest-get masks secret values, so its output holds no real reference. Do not save that output. Edit a manifest with deploy.manifest-patch.",
    { manifest: z.record(z.string(), z.unknown()) },
  );
  tool(
    "deploy.manifest-get",
    "Get a manifest by service+env. Secret env var values are masked as ***, so the output holds no real reference. Do not save the output with manifest-save. Edit a manifest with deploy.manifest-patch.",
    { ...svcEnv },
  );
  // CD-DEPLOY-MANIFEST-SET-SA: the HTTP route existed, but no MCP tool called it.
  tool(
    "deploy.manifest-patch",
    MANIFEST_PATCH_DESCRIPTION,
    {
      ...svcEnv,
      op: z.enum(MANIFEST_PATCH_OPS),
      value: z.record(z.string(), z.unknown()),
      dry_run: z.boolean().optional(),
    },
  );
  // CD-DEPLOY-MANIFEST-RETIRE: archive, delete the manifest, remove the graph entity, audit.
  tool("deploy.manifest-retire", MANIFEST_RETIRE_DESCRIPTION, {
    ...svcEnv,
    reason: z.string(),
    dry_run: z.boolean().optional(),
  });
  tool("deploy.manifest-list", "List manifests for an environment.", {
    env: z.string(),
  });
  tool("deploy.manifest-validate", "Return validation problems for a manifest.", {
    ...svcEnv,
  });
  // EP-117 shared-governance facilitators: owner (1) authors, consumers (N) depend.
  tool(
    "deploy.manifest-add-consumer",
    "Add a consumer workspace to a manifest (owner-gated). The consumer depends on this shared config.",
    { ...svcEnv, consumer: z.string() },
  );
  tool(
    "deploy.manifest-transfer-owner",
    "Transfer manifest ownership to another workspace (owner-gated).",
    { ...svcEnv, new_owner: z.string() },
  );
  // Decision D (2026-08-29): the ONE exception to the EP-117 write hard-block.
  // Grants (or revokes) write access to a non-owner workspace, but ONLY when
  // by_human is true — never self-granted by an agent, never by hierarchy.
  tool(
    "deploy.manifest-set-write-delegation",
    "Grant (or, with grant:false, revoke) delegated write access to a non-owner workspace on a manifest. Requires explicit human approval (by_human:true) and a justification — never call with by_human:true unless a human in this conversation explicitly authorized it.",
    {
      ...svcEnv,
      delegate_workspace_id: z.string(),
      justification: z.string(),
      by_human: z.boolean(),
      grant: z.boolean().optional(),
    },
  );
  tool(
    "deploy.manifest-who-owns",
    "Return the ownership markers (owner, consumers, platform_owned) of a manifest.",
    { ...svcEnv },
  );
  tool(
    "deploy.manifest-owned-by",
    "List manifests owned by a workspace (defaults to the caller). env optional.",
    { workspace: z.string().optional(), env: z.string().optional() },
  );
  tool(
    "deploy.manifest-consumed-by",
    "List manifests consumed by a workspace (defaults to the caller). env optional.",
    { workspace: z.string().optional(), env: z.string().optional() },
  );
  tool(
    "deploy.manifest-consumer-parity",
    "Cross-component ownership consistency (EP-117): flags ownership collisions (a service owned by >1 workspace) and consumer-affecting key drift. ok=false blocks.",
    {},
  );
  tool("deploy.manifest-audit", "Return security findings (secrets masked).", {
    ...svcEnv,
  });
  tool(
    "deploy.manifest-parity",
    "Cross-env manifest key-parity report (EP-115): flags env-var keys present for a service in some envs but absent in others (the incomplete-greenfield-manifest class). ok=false blocks. Also wired as a blocking check in deploy.preflight.",
    {},
  );
  tool(
    "deploy.reverse-engineer",
    "Reverse-engineer live deploy config (EP-115). For each service declared in the env manifests, read the live Cloud Run revision (vpc-connector, vpc-egress, env-var keys). Audit it against the manifest. It also reads the service account of the template and compares it with the accounts of the manifest. Any different account is a gap. Declaring a dedicated account while the live revision runs as the default account is a gap too. No account in the manifest gives a note and no gap. The notes are in the field notes of each service. Read-only; returns a gap report (vpc_connector missing → private resource unreachable, env-key drift). Each service is read under its RUNTIME name, not the logical name. Priority order (first match wins): manifest runtime_name, then workspace env runtime_name_overrides[service], then workspace env runtime_prefix + service, then the logical name. This is the same rule as in deploy.runbook-compile. Each service ends in exactly one state in live.state. The state `read` means a Cloud Run Service is found and its config is read; only then live.found=true. The state `job-exists-not-read` means no Service exists, but a Cloud Run Job with the same runtime name exists. Its config is not read. The state `not-found` means neither exists. The state `read-error` means gcloud failed for another reason in the Service or Job check. In this case the call stops with a 422 that names the service, the runtime name and the gcloud message. live.runtime_name shows the name that was read. Pass format brief for a short answer. It gives the count per live state, the number of drift items and one line per service. Each line shows the state, the runtime name and the reason. Pass service to get the full detail of one service by its logical name. An unknown name gives 404. Requires gcloud user auth (gcloud auth login), not ADC.",
    {
      project: z.string(),
      region: z.string(),
      env: z.string(),
      service: z.string().optional(),
    },
  );
  tool(
    "deploy.reconcile-graph",
    "Reconcile observed live config into the CMDB (EP-115 W1b — wizard step 6). It reads each service's live Cloud Run config. It MERGES the observed fields (vpc_connector, vpc_egress, observed_service_account, startup/liveness probe, live_env_keys, observed=true) into the metadata of its ICG `service` entity. The graph then reflects real state. Each service is read under its RUNTIME name, not the logical name. Priority order (first match wins): manifest runtime_name, then workspace env runtime_name_overrides[service], then workspace env runtime_prefix + service, then the logical name. This is the same rule as in deploy.runbook-compile. Each service ends in exactly one state. The state `read` means a Cloud Run Service is found and its config is read. The state `job-exists-not-read` means no Service exists, but a Cloud Run Job with the same runtime name exists. Its config is not read. The state `not-found` means neither exists. The state `read-error` means gcloud failed for another reason in the Service or Job check. The graph changes ONLY for state read, matched by the logical service name. Every other state, and a read service with no graph entity, goes to skipped with its reason. read-error stops the call with a 422 that names the service, the runtime name and the gcloud message, before any write. Idempotent; write-only annotation that never mutates manifests or infra and leaves deploy.reverse-engineer's report unchanged. Pass format brief for a short answer. It gives the lists updated and skipped, with the reason of each skipped service beside it. Requires gcloud user auth (gcloud auth login), not ADC. The full answer is {env, updated, skipped, reasons:{service: reason}}.",
    {
      project: z.string(),
      region: z.string(),
      env: z.string(),
    },
  );
  tool(
    "deploy.runbook-compile",
    "Compile the deployment runbook for (service, env) — EP-DEPLOYMENT-RUNBOOKS W1. Deterministic (zero LLM): reads the UKAR manifest and renders idempotent gcloud phases (preflight gate → apis → sa-iam → secrets-check → infra-deps → build-push → deploy with EVERY manifest-derived flag → verify). Greenfield and brownfield share the same runbook (describe||create + update). Persists via the runbook engine as type=deployment with id deploy-<service>-<env> (versioned upsert; recompiling unchanged content is a no-op). dry_run=true returns the rendered phases without persisting. runtime_prefix/runtime_name_overrides and env→project come from the scope workspace (workspace.cloud-project-add). Execute later with: ukar-cli runbook run deploy-<service>-<env> --param project=<id> --param region=<region>.",
    {
      service: z.string(),
      env: z.string(),
      dry_run: z.boolean().optional(),
    },
  );

  // --- Manifest mutations (return the re-validated manifest) ---
  tool(
    "deploy.manifest-add-env-var",
    "Add one env var (env_var) or a batch (env_vars, atomic) to a service manifest. Provide env_vars to add many in a single call — it takes precedence over env_var and is applied all-or-nothing. dry_run runs the EP-117 governance gate only, without mutating. Canonical model: env-level config shared across services lives in iac_config (single source); use this tool only for service-specific env vars.",
    {
      ...svcEnv,
      env_var: z
        .object({
          key: z.string(),
          value: z.string().optional(),
          secret: z.boolean().optional(),
        })
        .optional(),
      env_vars: z
        .array(
          z.object({
            key: z.string(),
            value: z.string().optional(),
            secret: z.boolean().optional(),
          }),
        )
        .optional(),
      dry_run: z.boolean().optional(),
    },
  );
  tool("deploy.manifest-remove-env-var", "Remove an env var by key.", {
    ...svcEnv,
    key: z.string(),
  });
  tool("deploy.manifest-add-flag", "Add a feature flag.", {
    ...svcEnv,
    flag: z.object({ name: z.string(), enabled: z.boolean() }),
  });
  tool("deploy.manifest-remove-flag", "Remove a feature flag by name.", {
    ...svcEnv,
    name: z.string(),
  });
  tool("deploy.manifest-add-service", "Add a backing service dependency.", {
    ...svcEnv,
    service_spec: z.object({ name: z.string(), version: z.string().optional() }),
  });
  tool("deploy.manifest-add-sa", "Add a service account.", {
    ...svcEnv,
    service_account: z.string(),
  });
  tool("deploy.manifest-add-iam", "Add an IAM binding.", {
    ...svcEnv,
    binding: z.object({ member: z.string(), role: z.string() }),
  });
  tool("deploy.manifest-set-network", "Set the network spec.", {
    ...svcEnv,
    network: z.object({
      vpc: z.string().optional(),
      subnet: z.string().optional(),
      ingress_internal: z.boolean().optional(),
    }),
  });
  tool("deploy.manifest-add-subscription", "Add a Pub/Sub subscription.", {
    ...svcEnv,
    subscription: z.string(),
  });
  tool("deploy.manifest-remove-subscription", "Remove a Pub/Sub subscription by name.", {
    ...svcEnv,
    subscription: z.string(),
  });
  tool(
    "deploy.manifest-add-param",
    "Declare a dependency (ParamRef) on an externally-versioned config resource (e.g. a GCP Parameter Manager parameter) that the service reads directly via API at runtime — never injected as an env var. Carries no value; the referenced resource's content and version history live entirely outside the manifest. dry_run runs the EP-117 governance gate only, without mutating.",
    {
      ...svcEnv,
      key: z.string(),
      reference: z.string(),
      dry_run: z.boolean().optional(),
    },
  );
  tool("deploy.manifest-remove-param", "Remove a ParamRef dependency by key.", {
    ...svcEnv,
    key: z.string(),
  });
  tool("deploy.manifest-set-workload", "Set the workload spec.", {
    ...svcEnv,
    workload: z.object({
      cpu: z.string().optional(),
      memory: z.string().optional(),
      min_instances: z.number().int().optional(),
      max_instances: z.number().int().optional(),
    }),
  });
  tool("deploy.manifest-set-use-groups", "Toggle workload identity groups.", {
    ...svcEnv,
    use_groups: z.boolean(),
  });

  // --- Pipeline ---
  tool("deploy.pipeline-init", "Create a pipeline run in pending state.", {
    id: z.string(),
    service: z.string(),
    version: z.string().optional(),
    env: z.string(),
  });
  tool("deploy.pipeline-promote", "Advance pipeline pending→running→promoted (blocked by gates).", {
    id: z.string(),
  });
  tool("deploy.pipeline-rollback", "Roll back a promoted pipeline.", { id: z.string() });
  tool("deploy.pipeline-retry", "Retry a failed pipeline (failed→running).", { id: z.string() });
  tool("deploy.pipeline-status", "Get a pipeline's current status.", { id: z.string() });
  tool("deploy.pipeline-history", "Get a pipeline's ordered event history.", { id: z.string() });

  // --- Gate ---
  const gateKey = {
    pipeline_id: z.string(),
    stage: z.string(),
    name: z.string(),
  };
  tool("deploy.gate-open", "Open a pending gate on a pipeline stage.", { ...gateKey });
  tool("deploy.gate-pass", "Pass a gate with evidence.", { ...gateKey, evidence: z.string().optional() });
  tool("deploy.gate-fail", "Fail a gate with evidence.", { ...gateKey, evidence: z.string().optional() });
  tool("deploy.gate-skip", "Skip a gate with justification.", { ...gateKey, evidence: z.string().optional() });
  tool("deploy.gate-list", "List all gates for a pipeline.", { pipeline_id: z.string() });
  tool("deploy.gate-blocking", "List gates currently blocking a pipeline.", { pipeline_id: z.string() });

  // --- Reconcile (fail-fast on missing cloud adapter) ---
  tool("deploy.reconcile", "Reconcile a manifest against live infra (fails fast if unavailable).", {
    ...svcEnv,
  });

  // --- Generation (return { rendered }) ---
  tool("deploy.generate-manifest", "Render a manifest document deterministically.", { ...svcEnv });
  tool("deploy.generate-pipeline", "Render a pipeline skeleton deterministically.", { ...svcEnv });

  // --- Viz (return { mermaid }) ---
  tool("deploy.viz-pipeline-topology", "Mermaid flowchart of a pipeline's stages and history.", {
    id: z.string(),
  });
  tool("deploy.viz-gate-dashboard", "Mermaid dashboard of a pipeline's gates by stage.", {
    pipeline_id: z.string(),
  });

  // --- Log observability ---
  tool(
    "deploy.log-list",
    "List recent pipeline runs for a workspace/service as deploy-log records. Returns [] when no runs exist.",
    {
      workspace_id: z.string().describe("Workspace identifier."),
      service: z.string().optional().describe("Filter by service name (omit for all services)."),
    },
  );
  tool(
    "deploy.log-parse",
    "Parse raw CI/CD log text into structured log entries with level detection (ERROR/WARN/INFO/DEBUG/FATAL). " +
      "Returns {entries:[{level, message, labels}]}.",
    { raw: z.string().describe("Raw log text (newline-separated lines).") },
  );
  tool(
    "deploy.log-assess",
    "Scan log lines for ERROR/FATAL/WARN patterns and return a health summary. " +
      "Returns {status: 'ok'|'warn'|'error', findings:[{severity, summary, line}]}.",
    { lines: z.array(z.string()).describe("Log lines to assess.") },
  );

  // --- Env-var scan ---
  tool(
    "deploy.manifest-env-var-scan",
    "Compare env vars declared in a manifest against env reads found in source code. Go sources " +
      "are AST-parsed with ONE level of helper indirection (envFloat(\"KEY\", ...) whose body calls " +
      "os.Getenv(param) counts as a read of KEY); TS/PY/SH are line-scanned. Returns {declared, " +
      "undeclared, reads_found, dynamic_reads, env_readers, warning}. reads_found=0 comes with an " +
      "explicit warning (empty undeclared is NOT proof of coverage). dynamic_reads counts " +
      "non-literal keys (process.env[expr], os.Getenv(var)). These keys are unanalysable. They are never silently ignored.",
    {
      ...svcEnv,
      source_dir: z.string().optional().describe("Source directory to scan for env var usage (omit to skip code scan)."),
    },
  );

  // --- Shell generation (medium) ---
  tool(
    "deploy.shell-generate",
    "Generate deploy/preflight/rollback shell scripts from a workspace's deploy manifests. " +
      "Returns {deploy, preflight, rollback} script strings.",
    {
      workspace_dir: z.string().describe("Absolute workspace directory."),
      project_id: z.string().describe("GCP project ID."),
      output_dir: z.string().optional().describe("Directory to write scripts (default: workspace_dir/scripts)."),
      region: z.string().optional().describe("GCP region (default: us-central1)."),
      artifact_registry: z.string().optional().describe("Artifact Registry host."),
      dry_run: z.boolean().optional().describe("If true, skip writing files; return content only."),
    },
  );

  // --- Manifest extras (medium) ---
  tool("deploy.manifest-group-list", "List backing service groups (Services[]) from a manifest.", { ...svcEnv });
  tool("deploy.manifest-group-show", "Get a single ServiceSpec from a manifest by group name.", {
    ...svcEnv,
    name: z.string().describe("Service group name."),
  });
  tool(
    "deploy.manifest-sync",
    "Validate a manifest and return {synced, problems:[]}. " +
      "Use to confirm the manifest is consistent before a deploy.",
    { ...svcEnv },
  );
  tool(
    "deploy.manifest-target-set",
    "Copy a manifest to a target environment. Copy ONLY to the NEXT env of the workspace's active " +
      "promotion ladder. The ladder is the workspace env `promotion_ladder`, default dev→qa→staging→prod. " +
      "acme-api runs dev→prod. Skipping steps or promoting sideways is a 422 naming the active " +
      "corridor. Returns {set:true, target_env}.",
    { ...svcEnv, target_env: z.string().describe("Destination environment name.") },
  );
  tool(
    "deploy.param-ingest",
    "Deterministic ingest of a parameter double source (parameter-seeds.ts × gcp-parameters.tf) " +
      "into the iac_config registry. Send the FILE CONTENTS (seeds_ts required, params_tf " +
      "optional); returns {entries, divergent, ts_only, tf_only, needs_source, prompts, " +
      "seed_plan}. TS×TF divergence is a nominal finding — never silently merged. apply=true " +
      "upserts one registry entry per (param, env of the active promotion ladder). Each entry holds the " +
      "materialized value, with the derivation rule as description. Prompts are stored as " +
      "prompt-ref:path(#hash). Content never enters the registry. Prompts declared only in the TF " +
      "(file(...)) are promoted to prompt-ref entries; TF keys with no TS counterpart stay in " +
      "tf_only as a finding (no name is invented). The seed_plan creates the parameter AND its v1 " +
      "version. A parameter with no version leaves the greenfield project valueless. The seed_plan is " +
      "create-only: an existing version is never updated. The seed_plan is HUMAN-GATED. Execute it via " +
      "ukar-cli. The core never mutates cloud.",
    {
      seeds_ts: z.string().describe("Full content of parameter-seeds.ts"),
      params_tf: z.string().optional().describe("Full content of gcp-parameters.tf"),
      envs: z.array(z.string()).optional().describe("Envs to materialize (default: the workspace's promotion ladder)"),
      apply: z.boolean().optional().describe("Persist into iac_config (default false = report only)"),
      project: z.string().optional().describe("Project id for the seed plan (default acme-api-<env>)"),
      prompt_hashes: z.record(z.string(), z.string()).optional().describe("Optional param-name → content hash appended to prompt-ref values"),
    },
  );
  tool(
    "deploy.infra-verify",
    "Run manifest validate + audit and return {ok, checks:[{name, status, detail}]}. " +
      "Aggregates pre-deploy safety checks for a service.",
    { ...svcEnv },
  );

  // --- Migration scan ---
  tool(
    "deploy.migrate-scan",
    "Scan a workspace for migration risks: undeclared env vars (os.Getenv/process.env), " +
      "gcloud IAM calls, and Pub/Sub references in .go/.ts/.py/.sh files. " +
      "Returns {findings:[{type, file, line, detail}]}.",
    { workspace_dir: z.string().describe("Absolute workspace directory to scan.") },
  );

  // --- Graph validation ---
  tool(
    "deploy.graph-validate",
    "Validate a deploy entity graph for missing attrs, unresolved refs, cycles, and OIDC issues. " +
      "Returns {ok, entity_count, order} on success or {ok:false, errors:[]} on failure.",
    { workspace_dir: z.string().describe("Absolute path to workspace directory containing deploy YAML files.") },
  );

  // --- Container tools ---
  tool(
    "deploy-container-generate",
    "Generate Dockerfile (multi-stage, pinned digests from iac/base-images.yaml), " +
      "entrypoint.sh (Cloud Run Job env-var injection, shellcheck validated), " +
      "and .dockerignore (security blocklist). Returns file paths and entrypoint SHA-256.",
    {
      output_dir: z.string().describe("Directory to write Dockerfile, entrypoint.sh, .dockerignore"),
      service_name: z.string().optional().describe("Cloud Run service name to validate"),
      bucket_name: z.string().optional().describe("GCS bucket name to validate"),
      repo_root: z.string().optional().describe("Repo root for locating iac/base-images.yaml (default: cwd)"),
    },
  );
  tool(
    "deploy-container-push",
    "Submit a container image to GCP Cloud Build via gcloud builds submit. " +
      "Audits build context for sensitive files before upload. " +
      "Returns sha256 image digest. Use preview=true to inspect without building.",
    {
      output_dir: z.string().optional().describe("Build context directory (default: workspace_dir)"),
      workspace_dir: z.string().optional().describe("Project root (default: cwd)"),
      tag: z.string().describe("Full image tag, e.g. us-central1-docker.pkg.dev/proj/repo/svc:v1.2.3"),
      registry: z.string().describe("Registry prefix without tag"),
      builder_sa: z.string().describe("Service account email for --service-account (required)"),
      preview: z.boolean().optional().describe("Scan build context and return metadata without building"),
    },
  );
  tool(
    "deploy-container-run",
    "Trigger a GCP Cloud Run Job execution with safety gates: " +
      "concurrent-guard, four-eyes for production, immutable sha256 digest enforcement, " +
      "polling until SUCCEEDED/FAILED. Returns executionId, status, durationSec.",
    {
      job_name: z.string().describe("Cloud Run Job name"),
      image_digest: z.string().describe("Container image digest (sha256:[a-f0-9]{64}) — mutable tags rejected"),
      environment: z.string().default("dev").describe("Target environment — 'production' requires four-eyes"),
      triggered_by: z.string().describe("Identity of the person/SA triggering the run"),
      workspace_dir: z.string().optional().describe("Workspace directory"),
      job_spec_path: z.string().optional().describe("Path to cloudrunjob.yaml for jobSpecHash"),
      poll_interval_ms: z.number().optional().describe("Polling interval ms (default 5000)"),
      timeout_ms: z.number().optional().describe("Total timeout ms (default 300000)"),
    },
  );
  tool(
    "deploy-cloudrun-spec",
    "Generate a Cloud Run Job YAML spec (cloudrunjob.yaml) with SA Role Envelope. " +
      "Validates image digest, secret versions (numeric), SA email, and VPC requirement for non-dev.",
    {
      output_dir: z.string().describe("Directory to write cloudrunjob.yaml"),
      job_name: z.string().describe("Cloud Run Job name"),
      project_id: z.string().describe("GCP project ID"),
      region: z.string().describe("GCP region (e.g. us-central1)"),
      image_digest: z.string().describe("Container image digest — sha256:[a-f0-9]{64}"),
      service_account_email: z.string().describe("SA email (name@project.iam.gserviceaccount.com)"),
      environment: z.enum(["dev", "staging", "production"]).describe("Deployment environment"),
      secrets: z.array(z.string()).default([]).describe("Secret refs as ENV_VAR=projects/P/secrets/NAME/versions/N"),
      vpc_connector: z.string().optional().describe("VPC connector — required for staging/production"),
    },
  );

  // --- Pre-deploy preflight ---
  tool(
    "deploy.preflight",
    "Aggregate pre-deploy safety checks. Returns {ok, checks:[{name, status, detail}]} with " +
      "status ok|will-create|warn|fail|skip. Data checks: manifest-validation, manifest-parity, " +
      "config-value-source, contract-evolution-gate (non-blocking). Cloud-real checks (W2, need " +
      "service+env + registered cloud project): cloud-apis, cloud-secrets, cloud-service-account, " +
      "cloud-image, cloud-drift, cloud-params — run READ-ONLY against the env's GCP project. " +
      "Status will-create means a resource is absent and the deployment runbook creates it (greenfield; never " +
      "blocks). Status fail means a resource is absent and the runbook does NOT create it (image, secret values, params, " +
      "project). Status fail also means a gcloud credential is missing (detail carries the remediation command). " +
      "Governance checks (need service+env): secret-source-declared and param-reference-declared. " +
      "In check secret-source-declared, every referenced secret needs a source declared in the human vault registry. " +
      "In check param-reference-declared, every ParamRef needs a reference declared in the registry AND matching the manifest's. " +
      "This check closes the gap where add-param's write-time gate only checks Key governance exists. " +
      "shared-resource-missing/intrinsic-param-conflict (blocking) and shared-resource-evolution " +
      "(warn) flag shared-infra drift (EP-SHARED-CHECKS). ok = no fail. With pipeline_id the " +
      "outcome is recorded as the pipeline's canonical `preflight` gate: fail blocks Promote " +
      "until a green re-run or an audited deploy.gate-skip. NOTE: passing service+env is what " +
      "makes the cloud-real and governance checks run at all. If you omit them (or never call " +
      "deploy.preflight before Promote), those checks report skip, which never blocks. " +
      "These checks are not currently mandatory (tracked separately as a follow-up).",
    {
      workspace_id: z.string().describe("Workspace identifier."),
      service: z.string().optional().describe("Service name (required for manifest validation)."),
      env: z.string().optional().describe("Target environment (required for manifest validation)."),
      pipeline_id: z.string().optional().describe("Pipeline ID (required for gate check)."),
    },
  );
}

/** Total number of deploy tools registered by registerDeployTools. */
// Bumped 62->65: +2 for deploy.manifest-add-param/remove-param
// (CD-DEPLOY-MANIFEST-PARAM-REF); +1 pre-existing drift this literal had
// already accumulated (tracked separately as CD-MCP-TOOLCOUNT-AUDIT) — same
// precedent as the `all` profile count below.
// Bumped 65->64 (found incidentally via CD-ORACLE-STALE-BACKLOG-CLEANUP-T07,
// while wiring icg.entity-refresh-status broke the "infra" profile's silent
// cross-cancellation): verified via a real registerDeployTools() spy
// (not regex) that actual registrations are 64, not 65 — this literal had
// drifted 1 too HIGH since the bump above. Also tracked under
// CD-MCP-TOOLCOUNT-AUDIT.
export const DEPLOY_TOOL_COUNT = 67;
