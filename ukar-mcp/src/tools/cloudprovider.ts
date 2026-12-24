/**
 * Cloud Provider MCP tool definitions — forwards POST /tools/cloudprovider.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/cloudprovider.go.
 * Zero business logic: each handler is a thin callTool forward.
 * SA keys and credential material are masked by the Go handler before reaching here.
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

/** Number of tools registered by registerCloudProviderTools. */
export const CLOUDPROVIDER_TOOL_COUNT = 6;

/** Registers all cloudprovider.* tools on `server`. */
export function registerCloudProviderTools(server: McpServer, client: CoreClient): void {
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

  tool(
    "cloudprovider.gcp-provision-resource",
    "Provision a GCP cloud resource via gcloud CLI. Supports: compute-instance, storage-bucket, pubsub-topic, service-account, iam-binding. Use dry_run=true to preview the command without executing. Credential material is masked in all outputs.",
    {
      resourceType: z.enum(["compute-instance", "storage-bucket", "pubsub-topic", "service-account", "iam-binding"])
        .describe("GCP resource type to provision"),
      name: z.string().describe("Resource name"),
      project: z.string().describe("GCP project ID"),
      region: z.string().optional().describe("GCP region (e.g. europe-west3)"),
      config: z.record(z.string(), z.string()).optional().describe("Provider-specific parameters (zone, machine-type, location, member, role)"),
      dryRun: z.boolean().optional().default(false).describe("Preview command without executing"),
    },
  );

  tool(
    "cloudprovider.gcp-deprovision-resource",
    "Remove a GCP cloud resource via gcloud CLI. Supports: compute-instance, storage-bucket, pubsub-topic, service-account.",
    {
      resourceType: z.enum(["compute-instance", "storage-bucket", "pubsub-topic", "service-account"])
        .describe("GCP resource type to remove"),
      name: z.string().describe("Resource name"),
      project: z.string().describe("GCP project ID"),
    },
  );

  tool(
    "cloudprovider.gcp-provision-status",
    "Check whether a GCP cloud resource currently exists. Returns ok=true if found, ok=false if not found or an error occurred.",
    {
      resourceType: z.enum(["compute-instance", "storage-bucket", "pubsub-topic", "service-account"])
        .describe("GCP resource type to check"),
      name: z.string().describe("Resource name"),
      project: z.string().describe("GCP project ID"),
    },
  );

  tool(
    "cloudprovider.gcp-iam-bind",
    "Add an IAM policy binding on a GCP project or resource. Credential material is masked. Example: bind serviceAccount:sa@proj.iam.gserviceaccount.com to roles/storage.objectViewer on projects/my-project.",
    {
      member: z.string().describe("IAM member (e.g. serviceAccount:sa@project.iam.gserviceaccount.com)"),
      role: z.string().describe("IAM role (e.g. roles/storage.objectViewer)"),
      resource: z.string().describe("Resource to bind on (e.g. projects/my-project)"),
    },
  );

  tool(
    "cloudprovider.gcp-region-advisor",
    "Recommend GCP regions ranked by compliance, latency, and cost. Use euRequired=true to enforce GDPR/EU data residency. Returns regions ordered by score (higher = better).",
    {
      euRequired: z.boolean().optional().default(false).describe("Only return EU-compliant regions (GDPR)"),
      maxLatencyMs: z.number().int().optional().default(0).describe("Maximum acceptable latency from EU (0 = no limit)"),
      maxCostTier: z.number().int().min(0).max(3).optional().default(0).describe("Maximum cost tier 1-3 (0 = no limit)"),
      topN: z.number().int().optional().default(5).describe("Maximum number of regions to return"),
    },
  );

  tool(
    "cloudprovider.infra-region-advisor",
    "Multi-cloud region recommendation across GCP, AWS, and Azure. Scores regions by EU compliance, latency from Europe, and cost tier. Use preferProvider to rank a specific cloud higher.",
    {
      euRequired: z.boolean().optional().default(false).describe("Only return EU-compliant regions"),
      maxLatencyMs: z.number().int().optional().default(0).describe("Maximum latency from EU in ms (0 = no limit)"),
      maxCostTier: z.number().int().min(0).max(3).optional().default(0).describe("Maximum cost tier 1-3 (0 = no limit)"),
      preferProvider: z.enum(["gcp", "aws", "azure", ""]).optional().default("").describe("Boost score for this provider"),
      topN: z.number().int().optional().default(10).describe("Maximum regions to return"),
    },
  );
}
