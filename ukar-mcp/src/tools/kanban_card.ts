/**
 * Kanban board + card MCP tool definitions — forwards POST /tools/kanban.*
 * (board-view/wip/stats + card lifecycle) to ukar-core. Extracted from kanban.ts
 * in EP-070 W2c; registered under the ukar-kanban profile. Thin forwards only.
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

/** Number of kanban board + card tools registered. */
export const KANBAN_CARD_TOOL_COUNT = 27;

/** Registers kanban board + card tools on `server`. */
export function registerKanbanCardTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // --- Kanban board ---
  server.registerTool(
    "kanban.board-view",
    {
      description: "Render the kanban board for a workspace.",
      inputSchema: {
        workspace_id: z.string().optional(),
        include_done: z.boolean().optional(),
      },
    },
    fwd("kanban.board-view"),
  );
  server.registerTool(
    "kanban.board-wip",
    {
      description: "Show work-in-progress summary across all cards.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.board-wip"),
  );
  server.registerTool(
    "kanban.board-stats",
    {
      description: "Return throughput and cycle-time statistics for the board.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.board-stats"),
  );

  // --- Kanban card ---
  server.registerTool(
    "kanban.card-create",
    {
      description: "Create a new kanban card. Under card policy v2 the call is refused with HTTP 422 and the order. This happens for a description over 1,000 characters, a criterion over 400 characters, or more than 6 criteria. Put the spec in a vault doc. The text must also pass the ASD-STE100 lint: English, at most 25 words in a description sentence and 20 in a criterion sentence.",
      inputSchema: {
        id: z.string(),
        workspace_id: z.string(),
        title: z.string(),
        description: z.string().optional(),
        priority: z.string().optional(),
        criteria: z.array(z.string()).optional(),
      },
    },
    fwd("kanban.card-create"),
  );
  server.registerTool(
    "kanban.card-get",
    {
      description: "Retrieve a kanban card by id. Pass workspace_id to resolve cards from workspaces other than the default.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional(), format: z.string().optional() },
    },
    fwd("kanban.card-get"),
  );
  server.registerTool(
    "kanban.card-list",
    {
      description: "List kanban cards, optionally filtered by status, epic, sprint, or workspace.",
      inputSchema: {
        status: z.string().optional(),
        epic_id: z.string().optional(),
        sprint_id: z.string().optional(),
        workspace_id: z.string().optional(),
        include_done: z.boolean().optional(),
        limit: z.number().optional(),
      },
    },
    fwd("kanban.card-list"),
  );
  server.registerTool(
    "kanban.card-move",
    {
      description:
        "Move a card to a new status column. Under card policy v2 a card leaves grooming only when it is sufficient. " +
        "It needs a title, 40 characters of description, a ref to the vault doc that ends in .md, and 2 criteria. " +
        "Otherwise the call is refused with HTTP 422 and the orders.",
      inputSchema: { id: z.string(), to: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-move"),
  );
  server.registerTool(
    "kanban.workspace-reassign",
    {
      description:
        "Re-stamp the workspace of a tree of kanban entities (epics, sprints, cards) from a source workspace to a registered target workspace, atomically (EP-066 W2 / CD-685). Returns the per-kind counts moved.",
      inputSchema: {
        target_workspace_id: z.string(),
        source_workspace_id: z.string().optional(),
        epic_ids: z.array(z.string()).optional(),
        sprint_ids: z.array(z.string()).optional(),
        card_ids: z.array(z.string()).optional(),
      },
    },
    fwd("kanban.workspace-reassign"),
  );
  server.registerTool(
    "kanban.card-update",
    {
      description: "Update title, description, or priority of a card. Under card policy v2 a description over 1,000 characters is refused with HTTP 422 and the order, and nothing of the call is stored. The description must also pass the ASD-STE100 lint: English, at most 25 words in a sentence.",
      inputSchema: {
        id: z.string(),
        title: z.string().optional(),
        description: z.string().optional(),
        priority: z.string().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-update"),
  );
  server.registerTool(
    "kanban.card-delete",
    {
      description: "Delete a kanban card.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-delete"),
  );
  server.registerTool(
    "kanban.card-assign",
    {
      description: "Assign a card to an agent.",
      inputSchema: { id: z.string(), agent: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-assign"),
  );
  server.registerTool(
    "kanban.card-assign-sprint",
    {
      description: "Assign a card to a sprint.",
      inputSchema: { id: z.string(), sprint_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-assign-sprint"),
  );
  server.registerTool(
    "kanban.card-assign-epic",
    {
      description: "Assign a card to an epic.",
      inputSchema: { id: z.string(), epic_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-assign-epic"),
  );
  server.registerTool(
    "kanban.card-criteria-add",
    {
      description: "Add an acceptance criterion to a card. Under card policy v2 a criterion over 400 characters, or a 7th criterion, is refused with HTTP 422 and the order. The criterion must also pass the ASD-STE100 lint: English, at most 20 words in a sentence.",
      inputSchema: { id: z.string(), description: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-criteria-add"),
  );
  server.registerTool(
    "kanban.card-criteria-meet",
    {
      description: "Mark an acceptance criterion as met by index.",
      inputSchema: { id: z.string(), index: z.number(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-criteria-meet"),
  );
  server.registerTool(
    "kanban.card-git-state",
    {
      description: "Record git lifecycle state for a card (phase + branch).",
      inputSchema: {
        id: z.string(),
        phase: z.string(),
        branch: z.string().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-git-state"),
  );
  server.registerTool(
    "kanban.card-depends-on",
    {
      description: "Add a dependency relationship from one card to another.",
      inputSchema: { id: z.string(), depends_on: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-depends-on"),
  );
  server.registerTool(
    "kanban.card-depends-on-remove",
    {
      description: "Remove a depends-on relationship from a card. Idempotent — removing an absent link is a no-op.",
      inputSchema: { id: z.string(), depends_on: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-depends-on-remove"),
  );
  server.registerTool(
    "kanban.card-blocked-by",
    {
      description: "Mark a card as blocked by another card.",
      inputSchema: { id: z.string(), blocked_by_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-blocked-by"),
  );
  server.registerTool(
    "kanban.card-unblock",
    {
      description: "Remove a blocked-by relationship from a card.",
      inputSchema: { id: z.string(), blocked_by_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-unblock"),
  );
  server.registerTool(
    "kanban.card-brief",
    {
      description: "Generate a concise brief for a card.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-brief"),
  );
  server.registerTool(
    "kanban.card-scope-doc",
    {
      description: "Attach a scope document path to a card.",
      inputSchema: { id: z.string(), path: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-scope-doc"),
  );
  server.registerTool(
    "kanban.card-close",
    {
      description: "Close and archive a completed card.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-close"),
  );
  server.registerTool(
    "kanban.card-field-get",
    {
      description: "Read a custom field value from a card.",
      inputSchema: { id: z.string(), key: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-field-get"),
  );
  server.registerTool(
    "kanban.card-field-set",
    {
      description: "Write a custom field value on a card. Under card policy v2 a description over 1,000 characters is refused with HTTP 422 and the order. A description must also pass the ASD-STE100 lint: English, at most 25 words in a sentence.",
      inputSchema: { id: z.string(), key: z.string(), value: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.card-field-set"),
  );
  server.registerTool(
    "kanban.card-array-op",
    {
      description: "Add (op add) or remove (op remove, with index) an entry of an array field of a card. The array is ac, the acceptance criteria. Under card policy v2 an add of a criterion over 400 characters, or of a 7th criterion, is refused with HTTP 422 and the order. A criterion must also pass the ASD-STE100 lint: English, at most 20 words in a sentence.",
      inputSchema: {
        id: z.string(),
        array: z.string(),
        op: z.string(),
        value: z.string(),
        index: z.number().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-array-op"),
  );
  server.registerTool(
    "kanban.card-transpile",
    {
      description: "Transpile a card's scope through a lens for context injection.",
      inputSchema: {
        id: z.string(),
        lens: z.string().optional(),
        expandRefs: z.boolean().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-transpile"),
  );
}

