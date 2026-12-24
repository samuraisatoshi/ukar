/**
 * Kanban Intelligence MCP tool definitions — forwards to ukar-core kanban.* endpoints.
 *
 * Tools (4):
 *   kanban.auto-groom        — Ollama-assisted scope doc generation for a card
 *   kanban.fast-track        — one-shot card create+groom (~90% token savings vs manual)
 *   kanban.board-gc          — bulk discard cleanup with dry_run support
 *   kanban.grooming-validate — SDD/TLA classification, AC completeness check, gate creation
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

/**
 * Number of tools registered by registerKanbanIntelTools.
 * kanban.auto-groom + kanban.fast-track + kanban.board-gc + kanban.grooming-validate
 */
export const KANBAN_INTEL_TOOL_COUNT = 4;

/** Registers kanban.auto-groom, kanban.fast-track, kanban.board-gc, kanban.grooming-validate on `server`. */
export function registerKanbanIntelTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "kanban.auto-groom",
    {
      description:
        "Generate an agent-readable scope doc and suggested AC for a kanban card using Ollama. " +
        "Replaces manual scope writing — output is dense plain text optimised for LLM agents.",
      inputSchema: z.object({
        title: z.string().describe("Card title."),
        description: z.string().optional().describe("Current card description."),
        epic_context: z.string().optional().describe("Epic title or context for better spec generation."),
        ollama_model: z.string().optional().describe("Ollama model override (default: server configured model)."),
        workspace_id: z.string().optional(),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("kanban.auto-groom", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "kanban.fast-track",
    {
      description:
        "One-shot card create+groom via Ollama. Generates scope doc + AC in a single call (~90% token savings vs manual grooming).",
      inputSchema: z.object({
        title: z.string().describe("New card title."),
        epic_id: z.string().optional().describe("Epic ID (e.g. EP-021)."),
        priority: z.enum(["high", "medium", "low"]).optional().describe("Card priority."),
        ollama_model: z.string().optional().describe("Ollama model override."),
        workspace_id: z.string().optional(),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("kanban.fast-track", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "kanban.board-gc",
    {
      description:
        "Identify and optionally discard stale kanban cards. Use dry_run=true to preview candidates before committing.",
      inputSchema: z.object({
        card_ids: z.array(z.string()).describe("Card IDs to evaluate for garbage collection."),
        dry_run: z.boolean().optional().describe("If true, only report candidates without discarding (default true)."),
        workspace_id: z.string().optional(),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("kanban.board-gc", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "kanban.grooming-validate",
    {
      description:
        "Validate the grooming quality of a kanban card. Runs the canonical grooming gate sequence in five steps. " +
        "(1) SDD/TLA classification — determines whether the card requires a formal TLA+/TLC spec " +
        "(sdd_tla_eval.requires_sdd_tla). (2) complexity_profile — measures scope and structural " +
        "complexity to guide decomposition. (3) ac_completeness — evaluates Acceptance Criteria " +
        "for coverage, testability, and format compliance. (4) suggested_tasks — decomposition " +
        "hints (cardtask titles + intent) the agent can use to create cardtasks. " +
        "(5) gate_created — true when a blocking gate was persisted on the card. " +
        "The gate is either the 'sdd-tla' gate (when a formal spec is required) or the " +
        "'ac-completeness' gate (when AC are insufficient). Returns {card_id, groomed, sdd_tla_eval, complexity_profile, " +
        "ac_completeness, suggested_tasks, gate_created, blocked}. " +
        "blocked=true means the card MUST NOT advance to ready — either AC are incomplete or a " +
        "formal specification is required before the card can be scheduled. " +
        "This is the action recommended by kanban.governance-validate / kanban.next-step " +
        "immediately after kanban.auto-groom during the grooming workflow. " +
        "Requires Ollama to be available inside ukar-core (returns HTTP 503 when unavailable). " +
        "Under card policy v2 a card over a limit of the shape, or not sufficient, gets orders at once. " +
        "A vault doc that is not a spec gets orders too. The check reads the doc once. It tests the size, the sections, the numbered steps of Operation and the code blocks. " +
        "It also tests the list of deliveries: an empty list and a list of more than 4 items each get one order. " +
        "Under v2 it adds an advisory note for each delivery with no active cardtask and for each active cardtask with no delivery. A note never blocks the card. " +
        "A text that fails the ASD-STE100 lint gets orders too: the description, each criterion and the vault doc. " +
        "A passive voice sentence gives only an advisory note. " +
        "No model is called and nothing is written. Returns HTTP 404 when the card does not exist.",
      inputSchema: z.object({
        card_id: z.string().describe("Card ID to validate (e.g. CD-431)."),
        workspace_id: z.string().optional(),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("kanban.grooming-validate", (input ?? {}) as Record<string, unknown>)),
  );
}
