/**
 * CD-AGENT-CONTEXT-RESOURCE: ResourceTemplate registration for
 *   ukar://{workspace_id}/agent-context/epic/{epic_id}
 *   ukar://{workspace_id}/agent-context/card/{card_id}
 *
 * workspace_id is a URI PATH SEGMENT, never the scheme — the scheme stays
 * "ukar://" so a single MCP-registered template can serve every workspace, but
 * the segment is forwarded as the resolve TARGET so ukar-core's
 * kanban.agent-context-resolve applies the same group WorkspaceAuthorizer as
 * cardtask.decompose against it (actor comes from CoreClient's own
 * X-Ukar-Workspace header, never from this URI).
 */

import {
  ResourceTemplate,
  type McpServer,
  type RegisteredResourceTemplate,
} from "@modelcontextprotocol/sdk/server/mcp.js";
import { isMcpToolError } from "../errors.js";
import { type CoreClient } from "../coreClient.js";

function firstValue(v: string | string[]): string {
  return Array.isArray(v) ? (v[0] ?? "") : v;
}

async function resolve(
  client: CoreClient,
  uri: URL,
  kind: "epic" | "card",
  workspaceID: string,
  id: string,
) {
  const body: Record<string, string> = { kind, workspace_id: workspaceID };
  if (kind === "epic") {
    body.epic_id = id;
  } else {
    body.card_id = id;
  }

  const result = await client.callTool("kanban.agent-context-resolve", body);
  if (isMcpToolError(result)) {
    throw new Error(result.content.map((c) => c.text).join("\n"));
  }
  return {
    contents: [{ uri: uri.href, mimeType: "application/json", text: JSON.stringify(result, null, 2) }],
  };
}

/**
 * Registers both agent-context ResourceTemplates on server. Returns the two
 * registrations (rather than void) so tests can invoke readCallback directly
 * without driving a full MCP resources/read round-trip.
 */
export function registerAgentContextResources(
  server: McpServer,
  client: CoreClient,
): { epic: RegisteredResourceTemplate; card: RegisteredResourceTemplate } {
  const epic = server.registerResource(
    "agent-context-epic",
    new ResourceTemplate("ukar://{workspace_id}/agent-context/epic/{epic_id}", { list: undefined }),
    {
      title: "Epic agent-context",
      description:
        "Epic-level EpicAgentProfile working context (skills/learnings/dos/donts) — workspace-scoped, group-authorized.",
      mimeType: "application/json",
    },
    async (uri, variables) =>
      resolve(client, uri, "epic", firstValue(variables.workspace_id), firstValue(variables.epic_id)),
  );

  const card = server.registerResource(
    "agent-context-card",
    new ResourceTemplate("ukar://{workspace_id}/agent-context/card/{card_id}", { list: undefined }),
    {
      title: "Card agent-context",
      description:
        "Merged epic+card working context plus the card's recorded artifact ledger — workspace-scoped, group-authorized.",
      mimeType: "application/json",
    },
    async (uri, variables) =>
      resolve(client, uri, "card", firstValue(variables.workspace_id), firstValue(variables.card_id)),
  );

  return { epic, card };
}
