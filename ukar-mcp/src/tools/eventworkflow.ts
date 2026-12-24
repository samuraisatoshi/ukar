/**
 * Event-Workflow MCP tool definitions — forwards POST /tools/event-workflow.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/eventworkflow.go. Zero
 * business logic: each handler is a thin callTool forward.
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

/** Number of tools registered by registerEventWorkflowTools. */
export const EVENT_WORKFLOW_TOOL_COUNT = 6;

/** Registers all event-workflow.* tools on `server`. */
export function registerEventWorkflowTools(server: McpServer, client: CoreClient): void {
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
    "event-workflow.show",
    "Display the event workflow topology from event-workflow.ukar.yaml. Shows pipeline stages, topics, subscriptions, session state machine, and invariants.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
    },
  );

  tool(
    "event-workflow.validate",
    "Validate event-workflow.ukar.yaml against all invariants and structural rules. Checks: SingleSubscriber, OIDC on push subs, DLQ on topics, TerminalAbsorbing, session cycle detection, topic-subscription consistency.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
    },
  );

  tool(
    "event-workflow.topic-add",
    "Generate a YAML snippet to add a Pub/Sub topic declaration to event-workflow.ukar.yaml. Returns the block to paste into the manifest.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
      topic: z.string().describe("Topic key in manifest (e.g. upload-finalized)"),
      name: z.string().optional().describe("GCP topic name (defaults to key)"),
      publisher: z.string().describe("Service that publishes to this topic"),
      subscriber: z.string().describe("Service that subscribes to this topic"),
      dlq: z.string().optional().describe("DLQ topic name (recommended)"),
    },
  );

  tool(
    "event-workflow.subscription-add",
    "Generate a YAML snippet to add a push subscription to event-workflow.ukar.yaml. Enforces OIDC auth config for push subscriptions.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
      key: z.string().describe("Subscription key in manifest"),
      topic: z.string().describe("Topic key this subscribes to"),
      type: z.enum(["push", "pull"]).default("push").describe("Delivery type"),
      endpoint: z.string().describe("Push endpoint URL"),
      ackDeadlineSeconds: z.number().min(10).max(600).default(60).describe("Ack deadline (10–600s)"),
      oidcServiceAccount: z.string().optional().describe("OIDC service account email (required for push)"),
      dlqTopic: z.string().optional().describe("DLQ topic name"),
      maxDeliveryAttempts: z.number().optional().default(5).describe("Max delivery attempts for DLQ"),
    },
  );

  tool(
    "event-workflow.session-spec",
    "Generate a TLA+ specification skeleton from the session state machine declared in event-workflow.ukar.yaml. Ready for model checking with TerminalAbsorbing and MonotonicProgress invariants.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
      sessionType: z.string().optional().describe("Module name override (defaults to 'Session')"),
    },
  );

  tool(
    "event-workflow.diff",
    "Compare the current event-workflow.ukar.yaml with the last cached version (drift detection). Note: diff is not yet fully implemented — returns status 'not-implemented' with a note.",
    {
      workspaceId: z.string().describe("Workspace identifier"),
    },
  );
}
