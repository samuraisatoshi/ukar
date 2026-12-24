/**
 * CardTask MCP tool definitions (CD-329, RF-15/16/17) — forwards POST
 * /tools/cardtask.* to ukar-core. Extracted from kanban.ts in EP-070 W2c;
 * registered under the ukar-kanban profile. Thin forwards only.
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

/** Number of cardtask.* tools registered. */
export const CARDTASK_TOOL_COUNT = 9;

/** Registers all cardtask.* tools on `server`. */
export function registerCardtaskTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "cardtask.create",
    {
      description:
        "Create a new CardTask: an atomic unit of work decomposed from a parent Card (RF-15). " +
        "Returns the created task in draft status.",
      inputSchema: {
        id:      z.string().describe("Unique task ID, e.g. CT-001"),
        card_id: z.string().describe("Parent Card ID for traceability"),
        workspace_id: z.string().optional().describe(
          "Target workspace to create the task in (default: caller's own workspace). " +
          "Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B3).",
        ),
        contract: z.object({
          card_summary:         z.string().describe("Concise statement of the Card's goal (only Card context the teammate sees)"),
          unit_type:            z.enum(["aggregate","class","interface"]).describe("DDD boundary kind"),
          unit_name:            z.string().describe("Fully-qualified module name, e.g. domain/cardtask.CardTask"),
          preconditions:        z.array(z.string()).optional(),
          postconditions:       z.array(z.string()).optional(),
          invariants_ref:       z.array(z.string()).optional(),
          acceptance_criteria:  z.array(z.string()).optional(),
          dependencies:         z.array(z.string()).optional().describe("Task IDs that must reach validated before dispatch"),
          allowed_tools:        z.array(z.string()).optional().describe("Minimum tool subset for teammate (RF-16)"),
          satisfies_criteria:   z.array(z.number().int()).optional().describe("Parent card criterion indices that this task satisfies."),
          implements_rules:     z.array(z.string()).optional().describe("Business rule IDs that this task enforces."),
          targets_capability:   z.string().optional().describe("Capability ID that this task realizes."),
          addresses_problems:   z.array(z.string()).optional().describe("Problem IDs that this task addresses."),
        }),
      },
    },
    fwd("cardtask.create"),
  );

  server.registerTool(
    "cardtask.get",
    {
      description: "Retrieve a CardTask by its ID including its full TaskContract.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("cardtask.get"),
  );

  server.registerTool(
    "cardtask.list",
    {
      description: "List all CardTasks for a parent card, ordered by creation time.",
      inputSchema: { card_id: z.string().describe("Parent Card ID to filter by"), workspace_id: z.string().optional() },
    },
    fwd("cardtask.list"),
  );

  server.registerTool(
    "cardtask.move",
    {
      description:
        "Transition a CardTask through its FSM lifecycle: draft→ready→doing→validated→integrated, " +
        "or discard it (draft/ready/doing→discarded, reason required). " +
        "Rejects invalid transitions with a clear error.",
      inputSchema: {
        id: z.string(),
        to: z.enum(["ready","doing","validated","integrated","draft","discarded"]).describe("Target FSM state"),
        reason: z.string().optional().describe("Required when to=\"discarded\""),
        workspace_id: z.string().optional(),
      },
    },
    fwd("cardtask.move"),
  );

  server.registerTool(
    "cardtask.update",
    {
      description: "Update mutable fields of a CardTask (worktree_path, validation_report).",
      inputSchema: {
        id:                z.string(),
        worktree_path:     z.string().optional(),
        validation_report: z.string().optional(),
        workspace_id:      z.string().optional(),
      },
    },
    fwd("cardtask.update"),
  );

  server.registerTool(
    "cardtask.decompose",
    {
      description:
        "RF-15: Decompose a Card into atomic CardTasks, each with a TaskContract. " +
        "Supply explicit units for precise decomposition, or omit to derive one Task per AC. " +
        "Under card policy v2 a call with no units makes one task for each delivery of the vault doc. " +
        "The call answers HTTP 422 when the doc gives no usable list of deliveries: the list has 1 to 4 items. " +
        "A call with units works as before. A rerun keeps the tasks that exist. " +
        "Returns the created tasks in draft status.",
      inputSchema: {
        card_id: z.string().describe("Card to decompose"),
        workspace_id: z.string().optional().describe(
          "Target workspace to decompose into (default: caller's own workspace). " +
          "Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B3).",
        ),
        units: z.array(z.object({
          type:            z.enum(["aggregate","class","interface"]).optional(),
          name:            z.string().describe("DDD module name"),
          preconditions:   z.array(z.string()).optional(),
          postconditions:  z.array(z.string()).optional(),
          allowed_tools:   z.array(z.string()).optional(),
          satisfies_criteria: z.array(z.number().int()).optional().describe("Parent card criterion indices that this unit satisfies."),
          invariants_ref:     z.array(z.string()).optional().describe("Invariant IDs that this unit verifies."),
          implements_rules:   z.array(z.string()).optional().describe("Business rule IDs that this unit enforces."),
          targets_capability: z.string().optional().describe("Capability ID that this unit realizes."),
          addresses_problems: z.array(z.string()).optional().describe("Problem IDs that this unit addresses."),
        })).optional().describe("One entry per atomic task; if omitted, derived from Card AC (card policy v2: one per delivery of the vault doc)"),
      },
    },
    fwd("cardtask.decompose"),
  );

  server.registerTool(
    "cardtask.dispatch",
    {
      description:
        "Dispatch a ready CardTask to a teammate. The tool provisions a git worktree. " +
        "It builds a minimal prompt (TaskContract only — no full Card description, no sibling Tasks). " +
        "It transitions the task to doing. It returns the worktree path + prompt.",
      inputSchema: {
        id: z.string().describe("Task ID to dispatch (must be in ready status)."),
        workspace_id: z.string().optional().describe(
          "Target workspace to dispatch into (default: caller's own workspace). " +
          "Cross-workspace only allowed orchestrator→component within the same group (CD-ORCHOPS-B2).",
        ),
      },
    },
    fwd("cardtask.dispatch"),
  );

  server.registerTool(
    "cardtask.validate",
    {
      description:
        "Evaluate a teammate's delivery for a CardTask against the parent Card's acceptance " +
        "criteria. If approved: transitions task → validated and sets validated_at. " +
        "If rejected: keeps task in doing and stores the divergence report.",
      inputSchema: {
        id:                    z.string().describe("Task ID (must be in doing status)."),
        approved:              z.boolean().describe("true if the delivery satisfies all criteria."),
        report:                z.string().optional().describe("Evidence text from the teammate."),
        violated_criteria:     z.array(z.string()).optional().describe("Card criterion descriptions that were not met."),
        premise_id:            z.string().optional().describe("Active root premise ID for failure tracking."),
        premise_verified_id:   z.string().optional().describe("New distinct premise ID verified to unlock after two failures."),
        premise_evidence_kind: z.enum(["measured", "inferred", "guess"]).optional().describe("Epistemic label for premise verification (must be measured)."),
        premise_notes:         z.string().optional().describe("Summary of the measured premise check."),
        workspace_id:          z.string().optional(),
      },
    },
    fwd("cardtask.validate"),
  );

  server.registerTool(
    "cardtask.integrate",
    {
      description:
        "Transition all validated CardTasks for a card to integrated. " +
        "Returns 409 if any task is not yet validated.",
      inputSchema: {
        card_id: z.string().describe("Parent card ID whose tasks should be integrated."),
        workspace_id: z.string().optional(),
      },
    },
    fwd("cardtask.integrate"),
  );
}

