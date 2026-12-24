/**
 * GCP MCP tool definitions (EP-044 W2) — forwards POST /tools/gcp-* and
 * /tools/infra-region-advisor to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/gctools.go. Zero
 * business logic: each handler is a thin callTool forward. SA keys and
 * credential fields are rejected by the Go layer (ADC-only, OWASP A02).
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

/** Number of tools registered by registerGCPTools. */
export const GCP_TOOL_COUNT = 6;

/** Registers all GCP cloud-provider tools on `server`. */
export function registerGCPTools(server: McpServer, client: CoreClient): void {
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

  const bindingShape = z
    .array(z.object({ member: z.string(), role: z.string() }))
    .optional()
    .describe("Optional IAM bindings to attach at creation time");

  tool(
    "gcp-resource-create",
    "Provision a GCP resource (compute instance, storage bucket, or VPC network). " +
      "Authentication uses ADC exclusively — never pass service-account keys. " +
      "Requires GOOGLE_CLOUD_PROJECT and ADC to be configured on the server.",
    {
      id: z.string().describe("Resource name / identifier within the project"),
      type: z
        .enum(["compute", "storage", "networking", "iam"])
        .describe("Resource category to provision"),
      region: z.string().describe("GCP region (e.g. europe-west3)"),
      project: z.string().describe("GCP project ID"),
      bindings: bindingShape,
    },
  );

  tool(
    "gcp-resource-list",
    "List provisioned GCP resources (compute, storage, networking) in a project. " +
      "Optionally filter by type and/or status. Requires ADC.",
    {
      project: z.string().describe("GCP project ID to list resources in"),
      type: z
        .enum(["compute", "storage", "networking", "iam"])
        .optional()
        .describe("Filter by resource type (omit for all types)"),
      status: z
        .string()
        .optional()
        .describe("Filter by lifecycle status (e.g. provisioned)"),
    },
  );

  tool(
    "gcp-resource-delete",
    "Delete a provisioned GCP resource by its reference coordinates. " +
      "Returns 404 if the resource does not exist. Requires ADC.",
    {
      id: z.string().describe("Resource name / identifier"),
      type: z
        .enum(["compute", "storage", "networking"])
        .describe("Resource category"),
      project: z.string().describe("GCP project ID"),
      region: z
        .string()
        .optional()
        .describe("Region (required for compute resources)"),
    },
  );

  tool(
    "gcp-iam-bind",
    "Add a (member, role) IAM binding to a GCP resource's project policy. " +
      "The binding is merged into the existing policy — existing members are preserved. " +
      "SA key material must never be passed; use ADC.",
    {
      id: z.string().describe("Resource name"),
      type: z.string().describe("Resource type"),
      project: z.string().describe("GCP project ID"),
      region: z.string().optional().describe("Resource region"),
      member: z
        .string()
        .describe(
          "IAM member (e.g. serviceAccount:sa@project.iam.gserviceaccount.com)",
        ),
      role: z
        .string()
        .describe("IAM role (e.g. roles/storage.objectViewer)"),
    },
  );

  tool(
    "gcp-region-advisor",
    "Recommend the top-N GCP regions for a workload, scored by EU-compliance, " +
      "latency, and cost. Returns a ranked list with per-dimension scores and rationale. " +
      "Static analysis — no GCP credentials required.",
    {
      requireEuCompliance: z
        .boolean()
        .optional()
        .describe("Hard-filter to GDPR/EU-compliant regions only"),
      originRegion: z
        .string()
        .optional()
        .describe(
          "Reference region for relative latency scoring (e.g. europe-west3)",
        ),
      weightLatency: z
        .number()
        .optional()
        .describe("Relative weight for latency score (default equal thirds)"),
      weightCost: z
        .number()
        .optional()
        .describe("Relative weight for cost score"),
      weightCompliance: z
        .number()
        .optional()
        .describe("Relative weight for EU-compliance score"),
      topN: z
        .number()
        .int()
        .optional()
        .describe("Max recommendations to return (default 3)"),
    },
  );

  tool(
    "infra-region-advisor",
    "Multi-cloud region advisor: compare GCP and Azure regions side-by-side, " +
      "scored by EU-compliance, latency, and cost. Returns a comparative table per provider. " +
      "Pass provider='gcp' or provider='azure' to restrict to a single cloud. " +
      "Static analysis — no credentials required.",
    {
      requireEuCompliance: z
        .boolean()
        .optional()
        .describe("Hard-filter to GDPR/EU-compliant regions only"),
      originRegion: z
        .string()
        .optional()
        .describe("Reference region for relative latency scoring"),
      weightLatency: z
        .number()
        .optional()
        .describe("Relative weight for latency score"),
      weightCost: z.number().optional().describe("Relative weight for cost score"),
      weightCompliance: z
        .number()
        .optional()
        .describe("Relative weight for EU-compliance score"),
      topN: z
        .number()
        .int()
        .optional()
        .describe("Max recommendations per provider (default 3)"),
      provider: z
        .enum(["gcp", "azure"])
        .optional()
        .describe("Restrict to a single provider (omit for both)"),
    },
  );
}
