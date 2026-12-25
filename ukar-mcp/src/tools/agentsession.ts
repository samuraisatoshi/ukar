/**
 * Agent session MCP tool definitions — forwards to ukar-core agent session endpoints.
 *
 * Tools (15):
 *   agent.spawn          — Spawn an agent instance by profile ID
 *   agent.send           — Send a message to an agent (by ID or routing token)
 *   agent.broadcast      — Fan-out a message to multiple agents by selector
 *   agent.handoff        — Handoff a work item to a target agent
 *   agent.status         — Get handoff status for a work item
 *   agent.health         — Report agent instance health (heartbeat)
 *   agent.route          — Obtain a routing token for a capability
 *   agent.launch-domain  — Launch a domain-specific agent process
 *   agent.config.validate — Validate the agents.yaml config file
 *   agent.iam            — Declare a friendly alias for this session (A2A roster, EP-061)
 *   agent.roster         — List live A2A sessions for discovery (EP-061)
 *   agent.inbox-drain    — Drain (and ack) this session's pending A2A inbox messages
 *   agent.inbox-status   — Non-destructive count of this session's pending inbox messages
 *   agent.instances-list — List spawned domain-agent processes (active/stale), any session (CD-A2A-PROCESS-SUPERVISOR)
 *   agent.instances-kill — Kill a spawned domain-agent process by instance_id (CD-A2A-PROCESS-SUPERVISOR)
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
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

/** Number of tools registered by registerAgentSessionTools. */
export const AGENTSESSION_TOOL_COUNT = 17;

/** Registers all agent session and lifecycle tools on `server`. */
export function registerAgentSessionTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const fwdGet =
    (tool: string, pick: (input: Record<string, unknown>) => Record<string, string>) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callToolGet(tool, pick((input ?? {}) as Record<string, unknown>)));

  server.registerTool(
    "agent.spawn",
    {
      description:
        "Spawn an agent instance for a registered profile. Returns instance_id and health status. Idempotent — returns the existing healthy instance if one exists.",
      inputSchema: {
        agent_id: z.string().min(1).describe("Agent profile ID to spawn"),
      },
    },
    fwd("agent.spawn"),
  );

  server.registerTool(
    "agent.send",
    {
      description:
        "Send a message to an agent. Provide either agent_id (auto-spawns) or routing_token (from agent.route), and either message or compact (UAP/1 TSV body stamped server-side). Circuit breaker blocks if 3 consecutive failures occur.",
      inputSchema: {
        agent_id: z.string().optional().describe("Agent profile ID, alias, or session_id"),
        routing_token: z.string().optional().describe("Single-use routing token from agent.route"),
        message: z.string().min(1).optional().describe("Message payload to deliver"),
        workspace_id: z.string().optional().describe("Sender workspace_id for attribution and scoped API-key checks"),
        from_alias: z.string().optional().describe("Sender alias (verified against API-key binding or identity credential)"),
        sender_session: z
          .string()
          .optional()
          .describe("Announced A2A session_id of the sender (takes precedence over X-Ukar-Session-ID under HMAC enforcement)"),
        compact: z
          .object({
            type: z.enum(["ACK", "READY", "BLOCK", "HANDOFF", "VERDICT", "STATUS"]),
            ref: z.string().optional(),
            ev: z.string().optional(),
            blk: z.string().optional(),
            next: z.string().optional(),
          })
          .optional()
          .describe("Structured UAP/1 coordination body (ADR-017); server stamps ws, id, from, and v=0"),
      },
    },
    fwd("agent.send"),
  );

  server.registerTool(
    "agent.broadcast",
    {
      description:
        "Multicast one message to many agents in a single call (server-side fan-out to each identity's inbox), instead of N separate agent.send calls (EP-120). Exactly one selector: workspace (all agents of a workspace), all_workspaces (global — requires confirm_all_workspaces=true, blast-radius guard), or tuples (explicit [{workspace,alias}]). Residents (kind=fixed) only by default; set include_spawned to also reach spawned agents. transient sessions are never targeted. Returns broadcast_id + per-target results.",
      inputSchema: {
        workspace: z.string().optional().describe("Selector: all identities of this workspace"),
        all_workspaces: z.boolean().optional().describe("Selector: every workspace (gated by confirm_all_workspaces)"),
        tuples: z
          .array(z.object({ workspace: z.string(), alias: z.string() }))
          .optional()
          .describe("Selector: explicit set of workspace/alias targets"),
        include_spawned: z.boolean().optional().describe("workspace/all_workspaces: also target spawned agents (default: residents only)"),
        online_only: z.boolean().optional().describe("Skip offline identities"),
        confirm_all_workspaces: z.boolean().optional().describe("Required true to allow an all_workspaces broadcast"),
        message: z.string().optional().describe("Message payload (or use envelope)"),
        correlation_id: z.string().optional().describe("Correlate replies/dedup across the fan-out"),
      },
    },
    fwd("agent.broadcast"),
  );

  server.registerTool(
    "agent.handoff",
    {
      description:
        "Handoff a work item to a target agent. Creates a HandoffRequest with 2-minute ack deadline. Returns handoff_id and instance_id.",
      inputSchema: {
        work_item_id: z.string().min(1).describe("Work item identifier (e.g. card ID)"),
        target_agent: z.string().min(1).describe("Target agent profile ID"),
        instructions: z.string().optional().describe("Handoff instructions for the receiving agent"),
      },
    },
    fwd("agent.handoff"),
  );

  server.registerTool(
    "agent.status",
    {
      description: "Get handoff status for a work item. Omit work_item_id for a system-level summary.",
      inputSchema: {
        work_item_id: z.string().optional().describe("Work item ID to query handoffs for"),
      },
    },
    fwdGet("agent.status", (input) => {
      const params: Record<string, string> = {};
      if (typeof input.work_item_id === "string") params.work_item_id = input.work_item_id;
      return params;
    }),
  );

  server.registerTool(
    "agent.health",
    {
      description:
        "Report agent instance health (heartbeat). Rate-limited to 1 req/10s per instance. Requires registration_token matching UKAR_AGENT_TOKEN env var.",
      inputSchema: {
        instance_id: z.string().min(1).describe("Agent instance ID (sent as X-Agent-Instance-ID header)"),
        load: z.number().int().min(0).max(100).describe("Current CPU/workload percentage (0–100)"),
        registration_token: z.string().min(1).describe("Token matching UKAR_AGENT_TOKEN env var"),
      },
    },
    async (input: unknown): Promise<CallToolResult> => {
      const i = (input ?? {}) as Record<string, unknown>;
      const instanceID = typeof i.instance_id === "string" ? i.instance_id : "";
      const body = { load: i.load, registration_token: i.registration_token };
      return toResult(
        await client.callToolWithHeaders("agent.health", body, {
          "X-Agent-Instance-ID": instanceID,
        }),
      );
    },
  );

  server.registerTool(
    "agent.route",
    {
      description:
        "Obtain a single-use routing token for a capability. Token expires in 60 seconds. Rate-limited to 10 req/min. Use the token with agent.send.",
      inputSchema: {
        capability: z.string().min(1).describe("Required agent capability"),
        work_item_id: z.string().optional().describe("Work item this routing is for"),
      },
    },
    fwd("agent.route"),
  );

  server.registerTool(
    "agent.launch-domain",
    {
      description:
        "Launch a domain-specific agent process. Model override must be from the allowlist: anthropic/claude-sonnet-4-6, anthropic/claude-opus-4-8, anthropic/claude-haiku-4-5.",
      inputSchema: {
        agent_name: z.string().min(1).describe("Agent name as defined in agents.yaml"),
        model_override: z.string().optional().describe("Model override from allowlist"),
      },
    },
    fwd("agent.launch-domain"),
  );

  server.registerTool(
    "agent.config.validate",
    {
      description:
        "Validate the agents.yaml configuration file. Returns {valid, errors, warnings}. Checks: name format, domain, port range [8001–8999], duplicate ports, tool_filter allowlist.",
      inputSchema: {},
    },
    fwdGet("agent.config.validate", () => ({})),
  );

  server.registerTool(
    "agent.roster-announce",
    {
      description:
        "Self-register THIS session in the A2A roster — CLI-agnostic (claude-code, opencode, gemini-code, any MCP client). Announce is the prerequisite for agent.iam/agent.send addressing. Hooks/plugins call this automatically when installed; without them, call it yourself once per session. session_id is ANY stable unique string for this session (an injected UUID, a context session id, etc.). workspace attribution: pass workspace_id, or cwd (the server derives the workspace from it). Idempotent upsert — announcing again just refreshes presence.",
      inputSchema: {
        session_id: z.string().min(1).describe("Stable unique id for THIS session (any string; keep it constant for the session's lifetime)"),
        client: z.string().optional().describe("CLI/client name: claude-code | opencode | gemini-code | custom"),
        workspace_id: z.string().optional().describe("Workspace this agent represents (or pass cwd and let the server derive it)"),
        cwd: z.string().optional().describe("Working directory — used to derive workspace_id when not given"),
        branch: z.string().optional(),
        model: z.string().optional(),
        alias: z.string().optional().describe("Friendly name (can also be set later via agent.iam)"),
        kind: z.string().optional().describe("fixed | spawned | transient; empty = derived server-side"),
      },
    },
    fwd("agent.roster-announce"),
  );

  server.registerTool(
    "agent.roster-deregister",
    {
      description:
        "Remove THIS session from the A2A roster immediately (clean exit). CLI-agnostic; hooks/plugins call it automatically on session end when installed.",
      inputSchema: {
        session_id: z.string().min(1).describe("The session_id used at announce"),
      },
    },
    fwd("agent.roster-deregister"),
  );

  server.registerTool(
    "agent.iam",
    {
      description:
        "Declare a friendly alias for THIS session in the A2A roster (EP-061) — addressable by other agents without an env var. CLI-agnostic: works for ANY MCP client (claude-code, opencode, gemini-code, ...). Requires the session to be announced first — automatic when a SessionStart hook/plugin is installed; otherwise call agent.roster-announce once, then this. session_id must match the one announced.",
      inputSchema: {
        session_id: z.string().min(1).describe("This session's announced session_id"),
        alias: z.string().min(1).describe("Friendly name other agents use to address you"),
      },
    },
    fwd("agent.iam"),
  );

  server.registerTool(
    "agent.roster",
    {
      description:
        "List live A2A sessions (EP-061 roster): session_id, alias, client, cwd, branch, model, last_seen. Discover who is online and pick a target for agent.send (by alias or session_id). Sessions from ANY CLI appear here once announced.",
      inputSchema: {},
    },
    fwdGet("agent.roster", () => ({})),
  );

  const inboxAddressSchema = {
    instance_id: z.string().optional().describe("Agent instance ID to address directly"),
    agent_id: z.string().optional().describe("Stable profile name / session_id — the instance ID is derived from it"),
    workspace_id: z.string().optional().describe("Durable identity inbox: workspace_id (pair with alias)"),
    alias: z.string().optional().describe("Durable identity inbox: alias (pair with workspace_id)"),
    format: z.enum(["compact"]).optional().describe("Set 'compact' to return UAP/1 TSV lines in compact_lines and omit verbose messages"),
  };

  server.registerTool(
    "agent.inbox-drain",
    {
      description:
        "Drain YOUR OWN session's pending durable A2A inbox — destructive: returned messages are marked acked and never redelivered. Scoped remote mcp_api_keys must pass workspace_id and may drain only aliases, sessions, and instances they own. Returns {instance_id, messages, count}, or {instance_id, format:'compact', compact_lines, count} when format='compact'.",
      inputSchema: inboxAddressSchema,
    },
    fwd("agent.inbox-drain"),
  );

  server.registerTool(
    "agent.inbox-status",
    {
      description:
        "Non-destructive count of YOUR OWN pending (unacked) A2A inbox messages. The addressing is the same as agent.inbox-drain: agent_id or instance_id is recommended. workspace_id+alias has no authorization check on this endpoint today. Only use it for your own identity. Use to confirm a sent message was consumed (pending drops to 0 once the recipient drains) without draining it yourself. Returns {pending}.",
      inputSchema: inboxAddressSchema,
    },
    fwd("agent.inbox-status"),
  );

  server.registerTool(
    "agent.instances-list",
    {
      description:
        "List every domain-agent process spawned via `claude --background` in this repo (CD-A2A-PROCESS-SUPERVISOR). The list has active and stale processes. Any session can see them, not only the one that spawned it. This is because the supervisor lives in the single shared ukar-core process. Returns {instances:[{instance_id, name, cwd, state, status, started_at}], count}. Use started_at + state to judge staleness; use agent.instances-kill to terminate.",
      inputSchema: {},
    },
    fwdGet("agent.instances-list", () => ({})),
  );

  server.registerTool(
    "agent.instances-kill",
    {
      description:
        "Kill a spawned domain-agent process by instance_id (from agent.instances-list), via `claude stop` (CD-A2A-PROCESS-SUPERVISOR). Idempotent — an unknown or already-dead instance_id does not error. Destructive — requires registration_token matching UKAR_AGENT_TOKEN (same secret as agent.health); 503 if that env var is not configured at boot (fail-closed).",
      inputSchema: {
        instance_id: z.string().min(1).describe("Instance ID from agent.instances-list"),
        registration_token: z.string().min(1).describe("Token matching UKAR_AGENT_TOKEN env var"),
      },
    },
    fwd("agent.instances-kill"),
  );
}
