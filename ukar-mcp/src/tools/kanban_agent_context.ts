/**
 * Kanban agent-context MCP tool definitions — forwards to ukar-core's
 * kanban.agent-profile-*, kanban.agent-context-resolve, kanban.card-artifact-*
 * and kanban.epic-artifact-list endpoints (CD-AGENT-PROFILE-HIERARCHY, CD-CARD-ARTIFACT-LEDGER,
 * CD-AGENT-CONTEXT-RESOURCE, CD-KANBAN-AGENT-PROFILE-MCP-WIRING-GAP).
 *
 * Distinct from the global agentregistry identity (agent.register/-activate/
 * -update/-list/-profile): these 7 tools carry epic/card-SCOPED working
 * context (skills/learnings/dos/donts) and an explicit file-artifact ledger —
 * both feed kanban.epic-complete's adversarial gate. Real Go handlers existed
 * and were tested since their original cards but were never wired here.
 *
 * Tools (7):
 *   kanban.agent-profile-epic-set   — set/replace an epic's working profile
 *   kanban.agent-profile-card-set   — set/replace a card's working profile
 *   kanban.agent-profile-resolve    — resolve a card's effective profile
 *   kanban.agent-context-resolve    — combined profile+artifacts by kind (epic|card)
 *   kanban.card-artifact-record     — record file paths produced/touched by a card
 *   kanban.card-artifact-list       — list a card's recorded artifact file paths
 *   kanban.epic-artifact-list       — list an epic's recorded artifact file paths (union of its cards)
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

/** Number of tools registered by registerKanbanAgentContextTools. */
export const KANBAN_AGENT_CONTEXT_TOOL_COUNT = 7;

/** Registers the kanban agent-context/artifact-ledger tools on `server`. */
export function registerKanbanAgentContextTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "kanban.agent-profile-epic-set",
    {
      description:
        "Sets (replaces wholesale) an epic's working context profile — skills/learnings/dos/donts an agent should carry into any card under this epic. workspace_id defaults to the caller's resolved workspace when omitted.",
      inputSchema: {
        epic_id: z.string(),
        workspace_id: z.string().optional(),
        skills: z.array(z.string()).optional(),
        learnings: z.array(z.string()).optional(),
        dos: z.array(z.string()).optional(),
        donts: z.array(z.string()).optional(),
      },
    },
    fwd("kanban.agent-profile-epic-set"),
  );

  server.registerTool(
    "kanban.agent-profile-card-set",
    {
      description:
        "Sets (replaces wholesale) a card's own working context profile — skills/learnings/dos/donts specific to this card, layered on top of its epic's profile by kanban.agent-profile-resolve.",
      inputSchema: {
        card_id: z.string(),
        workspace_id: z.string().optional(),
        skills: z.array(z.string()).optional(),
        learnings: z.array(z.string()).optional(),
        dos: z.array(z.string()).optional(),
        donts: z.array(z.string()).optional(),
      },
    },
    fwd("kanban.agent-profile-card-set"),
  );

  server.registerTool(
    "kanban.agent-profile-resolve",
    {
      description:
        "Resolves a card's EFFECTIVE working profile (its own profile merged over its epic's, when set). Returns 404 when the card doesn't exist.",
      inputSchema: {
        card_id: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.agent-profile-resolve"),
  );

  server.registerTool(
    "kanban.agent-context-resolve",
    {
      description:
        "Combined profile+artifacts lookup by kind: kind=epic returns {kind, profile, artifacts:[]} (artifacts always empty — the ledger is card-scoped); kind=card returns {kind, profile, artifacts} via kanban.agent-profile-resolve + kanban.card-artifact-list. Cross-workspace target (workspace_id different from the caller's) requires group membership — 403 otherwise.",
      inputSchema: {
        kind: z.enum(["epic", "card"]),
        epic_id: z.string().optional().describe("Required when kind=epic."),
        card_id: z.string().optional().describe("Required when kind=card."),
        workspace_id: z.string().optional().describe("Target workspace; defaults to the caller's own."),
      },
    },
    fwd("kanban.agent-context-resolve"),
  );

  server.registerTool(
    "kanban.card-artifact-record",
    {
      description:
        "Records file paths produced/touched by a card in its artifact ledger — explicit, additive bookkeeping that feeds kanban.epic-artifact-list and, transitively, kanban.epic-complete's adversarial gate.",
      inputSchema: {
        card_id: z.string(),
        file_paths: z.array(z.string()),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-artifact-record"),
  );

  server.registerTool(
    "kanban.card-artifact-list",
    {
      description: "Lists the file paths recorded in a card's artifact ledger.",
      inputSchema: {
        card_id: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-artifact-list"),
  );

  server.registerTool(
    "kanban.epic-artifact-list",
    {
      description:
        "Lists the file paths recorded across every card under an epic (union, via LedgerService.ListByEpic). This is the full artifact ledger. The adversarial gate of kanban.epic-complete attacks this ledger against the epic's declared Sprint.Invariants.",
      inputSchema: {
        epic_id: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.epic-artifact-list"),
  );
}
