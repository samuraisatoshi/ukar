/**
 * Kanban MCP tool definitions — forwards POST /tools/{workspace,kanban,context,roadmap}.*
 * to ukar-core.
 *
 * Schemas mirror the request DTOs defined in EP-015 (CD-118–CD-123). Zero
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

/** Registers all workspace/kanban/context/roadmap tools on `server`. */
export function registerKanbanTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  // Helper for GET endpoints — passes params as query string.
  const fwdGet =
    (tool: string) =>
    async (input: Record<string, string | undefined>): Promise<CallToolResult> => {
      const params: Record<string, string> = {};
      for (const [k, v] of Object.entries(input)) {
        if (v !== undefined) params[k] = v;
      }
      return toResult(await client.callToolGet(tool, params));
    };

  // --- Workspace core tools extracted to tools/workspace_core.ts (EP-070 W2b) ---

  // workspace-bash -> system.bash in tools/system.ts (ukar-system, EP-070 W3)

  // --- Kanban board + card tools extracted to tools/kanban_card.ts (EP-070 W2c) ---

  // --- Kanban sprint ---
  server.registerTool(
    "kanban.sprint-create",
    {
      description: "Create a new sprint.",
      inputSchema: {
        id: z.string(),
        workspace_id: z.string().optional(),
        name: z.string(),
        goal: z.string().optional(),
        velocity_planned: z.number().int().optional(),
      },
    },
    fwd("kanban.sprint-create"),
  );

  server.registerTool(
    "kanban.sprint-activate",
    {
      description: "Activate a sprint, transitioning it to in-progress.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-activate"),
  );
  server.registerTool(
    "kanban.sprint-close",
    {
      description: "Close an active sprint.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-close"),
  );
  server.registerTool(
    "kanban.sprint-cancel",
    {
      description: "Cancel a sprint.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-cancel"),
  );
  server.registerTool(
    "kanban.sprint-get",
    {
      description: "Retrieve a sprint by id.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-get"),
  );
  server.registerTool(
    "kanban.sprint-list",
    {
      description: "List all sprints.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-list"),
  );
  server.registerTool(
    "kanban.sprint-backlog",
    {
      description: "List the backlog of cards assigned to a sprint.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-backlog"),
  );

  server.registerTool(
    "kanban.sprint-update",
    {
      description: "Update mutable fields of a sprint (goal, name, velocity_planned). Only provided fields are overwritten — patch semantics. Active and planning sprints are allowed; closed sprints are rejected with 422.",
      inputSchema: {
        id: z.string(),
        name: z.string().optional(),
        goal: z.string().optional(),
        velocity_planned: z.number().int().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.sprint-update"),
  );

  server.registerTool(
    "kanban.sprint-swap",
    {
      description: "Swap cards in an active sprint's frozen scope: removes remove_card_id (must be ready/backlog status) and assigns add_card_id. Writes a swap_note to the removed card. Only works on active sprints.",
      inputSchema: {
        sprint_id: z.string(),
        remove_card_id: z.string(),
        add_card_id: z.string(),
        reason: z.string().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.sprint-swap"),
  );

  server.registerTool(
    "kanban.sprint-conflict-detect",
    {
      description:
        "Detect whether a new demand conflicts with the current sprint goal. Fetches the sprint goal and uses LLM inference to return conflict_level (none/minor/major), reason, and actionable options.",
      inputSchema: {
        sprint_id: z.string(),
        new_demand: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.sprint-conflict-detect"),
  );

  server.registerTool(
    "kanban.sprint-replan",
    {
      description:
        "Partially close an active sprint for replanning. Closes the sprint recording actual velocity, returns carry_forward card IDs (non-done). Follow up: call kanban.sprint-create with a new goal, then assign carry-forward cards to the new sprint.",
      inputSchema: {
        id: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.sprint-replan"),
  );

  server.registerTool(
    "kanban.sprint-metrics",
    {
      description:
        "Return derived performance indicators for a sprint: duration_seconds (ClosedAt-StartedAt), planning_lead_time_seconds (StartedAt-CreatedAt), completion_rate (VelocityActual/VelocityPlanned). All metrics are computed from persisted fields — no extra data needed.",
      inputSchema: {
        id: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.sprint-metrics"),
  );

  server.registerTool(
    "kanban.sprint-orphan-scan",
    {
      description:
        "Scan the workspace for cards whose sprint_id no longer resolves to a real sprint. kb_cards.sprint_id has no FK constraint, so a deleted sprint leaves cards silently orphaned. Reassign these cards to the SP-ORPHAN sentinel sprint, created on demand. Idempotent — a second run reassigns nothing new. No parameters; scoped by the request's workspace.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.sprint-orphan-scan"),
  );


  // --- Kanban epic ---

  server.registerTool(
    "kanban.epic-create",
    {
      description: "Create a new epic.",
      inputSchema: {
        id: z.string(),
        workspace_id: z.string().optional(),
        title: z.string(),
        description: z.string().optional(),
        priority: z.string().optional(),
      },
    },
    fwd("kanban.epic-create"),
  );

  server.registerTool(
    "kanban.epic-start",
    {
      description: "Start an epic, transitioning it to in-progress.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-start"),
  );
  server.registerTool(
    "kanban.epic-pause",
    {
      description: "Pause an in-progress epic back to backlog without completing or discarding it, releasing the G-1 single-in-progress slot. epic-start accepts a previously paused epic the same as any other backlog epic.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-pause"),
  );
  server.registerTool(
    "kanban.epic-complete",
    {
      description: "Mark an epic as complete.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-complete"),
  );
  server.registerTool(
    "kanban.epic-approve",
    {
      description: "Approve an epic, optionally flagging human sign-off.",
      inputSchema: { id: z.string(), by_human: z.boolean().optional(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-approve"),
  );
  server.registerTool(
    "kanban.epic-get",
    {
      description: "Retrieve an epic by id.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-get"),
  );
  server.registerTool(
    "kanban.epic-list",
    {
      description: "List all epics.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-list"),
  );
  server.registerTool(
    "kanban.epic-update",
    {
      description: "Update title, description, or priority of an epic.",
      inputSchema: {
        id: z.string(),
        title: z.string().optional(),
        description: z.string().optional(),
        priority: z.string().optional(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.epic-update"),
  );
  server.registerTool(
    "kanban.epic-delete",
    {
      description: "Delete an epic.",
      inputSchema: { id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.epic-delete"),
  );

  // --- Gate & Governance ---
  server.registerTool(
    "kanban.gate-run",
    {
      description: "Execute a governance gate check for a card phase.",
      inputSchema: { card_id: z.string(), phase: z.string(), name: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.gate-run"),
  );
  server.registerTool(
    "kanban.gate-pass",
    {
      description: "Record a gate as passed with supporting evidence.",
      inputSchema: {
        card_id: z.string(),
        phase: z.string(),
        name: z.string(),
        evidence: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.gate-pass"),
  );
  server.registerTool(
    "kanban.gate-fail",
    {
      description: "Record a gate as failed with supporting evidence.",
      inputSchema: {
        card_id: z.string(),
        phase: z.string(),
        name: z.string(),
        evidence: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.gate-fail"),
  );
  server.registerTool(
    "kanban.gate-skip",
    {
      description: "Skip a gate with a written justification (evidence field). Server enforces Author != Judge.",
      inputSchema: {
        card_id: z.string(),
        phase: z.string(),
        name: z.string(),
        evidence: z.string(),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.gate-skip"),
  );
  server.registerTool(
    "kanban.card-waive-formal-drift",
    {
      description:
        "Waive formal drift on a card as an independent judge or human actor (Author != Judge enforced server-side).",
      inputSchema: {
        card_id: z.string(),
        reason: z.string().min(1),
        workspace_id: z.string().optional(),
      },
    },
    fwd("kanban.card-waive-formal-drift"),
  );
  server.registerTool(
    "kanban.gate-list",
    {
      description: "List all gates and their current status for a card.",
      inputSchema: { card_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.gate-list"),
  );
  server.registerTool(
    "kanban.next-step",
    {
      description: "Return the next recommended governance step for a card.",
      inputSchema: { card_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.next-step"),
  );
  server.registerTool(
    "kanban.next-work",
    {
      description:
        "Return the unblocked frontier of the dependency graph, at CardTask granularity. The frontier has the tasks in status ready whose parent Card is workable and whose Card/Sprint/Contract dependencies are resolved. It is capped to remaining WIP capacity. Pull-based alternative to listing the backlog freely — use this instead of kanban_card-list to pick up the next safe unit of work.",
      inputSchema: {
        workspace_id: z.string().optional(),
        agent_name: z.string().optional().describe("When set, only tasks unassigned or already assigned to this agent are considered."),
      },
    },
    fwd("kanban.next-work"),
  );
  server.registerTool(
    "kanban.governance-validate",
    {
      description: "Validate that a card satisfies all governance requirements.",
      inputSchema: { card_id: z.string(), workspace_id: z.string().optional() },
    },
    fwd("kanban.governance-validate"),
  );

  server.registerTool(
    "kanban.governance-policies",
    {
      description: "Return the current governance policy definitions.",
      inputSchema: { workspace_id: z.string().optional() },
    },
    fwd("kanban.governance-policies"),
  );

  // --- Context tools extracted to tools/context_session.ts (EP-070 W2b) ---

  // --- Roadmap tools extracted to tools/roadmap.ts (EP-070 W2a) ---
  // --- Swarm ---
  server.registerTool(
    "swarm.start",
    {
      description: "Start a swarm worker for a card branch. Reuse runId across all workers of the same run. Optional prompt starts a session on the selected runtime (opencode, acp, cli, or remote). Optional model uses providerID/modelID. Optional pool is cloud or local.",
      inputSchema: {
        workerId: z.string(),
        branch: z.string(),
        runId: z.string().min(1),
        prompt: z.string().min(1).optional(),
        model: z.string().regex(/^[^/\s]+\/\S+$/, "model must be providerID/modelID").optional(),
        runtime: z.enum(["opencode", "acp", "cli", "remote"]).optional(),
        pool: z.enum(["cloud", "local"]).optional(),
        sandbox: z.string().min(1).optional(),
        maxTurns: z.number().int().positive().optional(),
        orgRole: z.enum(["backlog", "research", "formalizer", "executor", "perf_demon", "lander"]).optional(),
      },
    },
    fwd("swarm.start"),
  );
  server.registerTool(
    "swarm.complete",
    {
      description: "Mark a swarm worker as completed. runId must match the one passed to swarm.start for this worker.",
      inputSchema: { workerId: z.string(), runId: z.string().min(1), cardRef: z.string().optional() },
    },
    fwd("swarm.complete"),
  );
  server.registerTool(
    "swarm.fail",
    {
      description: "Mark a swarm worker as failed. runId must match the one passed to swarm.start for this worker.",
      inputSchema: { workerId: z.string(), runId: z.string().min(1), reason: z.string().optional() },
    },
    fwd("swarm.fail"),
  );
  server.registerTool(
    "swarm.status",
    {
      description: "Get swarm snapshot or single worker status.",
      inputSchema: { workerId: z.string().optional() },
    },
    fwdGet("swarm.status"),
  );
  server.registerTool(
    "swarm.run-seal",
    {
      description: "Declare that runId's worker roster is final — no more swarm.start calls will be issued for this run. Required before the run can ever be detected as complete (CD-SWARM-RUN-AGGREGATE). Call this once after you start the LAST worker of a run. Otherwise the run appears complete as soon as its first worker finishes. Idempotent.",
      inputSchema: { runId: z.string().min(1) },
    },
    fwd("swarm.run-seal"),
  );
  server.registerTool(
    "swarm.run-status",
    {
      description: "List active swarm runs (cross-session). Returns {runId, port, workers, terminalWorkers, sealed} for every run with a live opencode serve process and/or known workers. A run can appear with only some fields populated if its server and its worker-tracking are transiently out of sync.",
      inputSchema: {},
    },
    fwdGet("swarm.run-status"),
  );
  server.registerTool(
    "swarm.run-teardown",
    {
      description: "Force-stop runId's shared opencode serve process even if it was never detected as naturally complete (e.g. a stuck run whose sole worker failed after the server started, so it never sealed). Requires registrationToken matching the server's UKAR_AGENT_TOKEN (same gate as agent.instances-kill) — fails closed with 503 if that token isn't configured.",
      inputSchema: { runId: z.string().min(1), registrationToken: z.string() },
    },
    fwd("swarm.run-teardown"),
  );

  // --- think-about-it -> tools/think.ts (ukar-workspace); bash-analyze/healthcheck/bootstrap + workspace-bash -> tools/system.ts (ukar-system) (EP-070 W3) ---

  // --- CardTask tools extracted to tools/cardtask.ts (EP-070 W2c) ---
}

// Bumped 35->36 (CD-KANBAN-EPIC-PAUSE-TOOL): +1 for kanban.epic-pause.
// Bumped 36->37 (CD-KANBAN-NEXT-WORK-MCP-TOOL): +1 for kanban.next-work.
export const KANBAN_TOOL_COUNT = 37;
