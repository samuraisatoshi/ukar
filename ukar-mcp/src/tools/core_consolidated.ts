/**
 * Consolidated intent-oriented tools and lean core profile (CD-ONTO-20).
 *
 * Exposes 3 action-dispatched tools (kanban.manage, ontology.manage, cardtask.manage)
 * plus 20 high-frequency core forwarders. Combined with context.pack, knowledge.search,
 * ref.read, and doc.summarize, the "core" profile registers exactly 27 tools.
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

function unknownActionError(family: string, action: string): CallToolResult {
  return {
    isError: true,
    content: [{ type: "text" as const, text: `Unsupported ${family} action: ${action}` }],
  };
}

const KANBAN_ACTION_MAP: Readonly<Record<string, string>> = {
  "next-step": "kanban.next-step",
  "board-view": "kanban.board-view",
  "card-get": "kanban.card-get",
  "card-list": "kanban.card-list",
  "card-create": "kanban.card-create",
  "card-move": "kanban.card-move",
  "card-assign": "kanban.card-assign",
  "card-update": "kanban.card-update",
  "card-criteria-meet": "kanban.card-criteria-meet",
  "card-scope-doc": "kanban.card-scope-doc",
  "sprint-list": "kanban.sprint-list",
  "sprint-get": "kanban.sprint-get",
  "sprint-activate": "kanban.sprint-activate",
  "epic-list": "kanban.epic-list",
  "epic-start": "kanban.epic-start",
  "epic-complete": "kanban.epic-complete",
  "ddr-record": "ddr.record",
  "ddr-review": "ddr.review",
  "ddr-get": "ddr.get",
  "ddr-list": "ddr.list",
};

const ONTOLOGY_ACTION_MAP: Readonly<Record<string, string>> = {
  "node-upsert": "ontology.node-upsert",
  "edge-link": "ontology.edge-link",
  "edge-unlink": "ontology.edge-unlink",
  lineage: "ontology.lineage",
  query: "ontology.query",
  summary: "ontology.summary",
  "drift-list": "ontology.drift-list",
  bootstrap: "ontology.bootstrap",
  "quarantine-promote": "ontology.quarantine-promote",
  mine: "ontology.mine",
  brief: "ontology.brief",
};

const CARDTASK_ACTION_MAP: Readonly<Record<string, string>> = {
  list: "cardtask.list",
  get: "cardtask.get",
  create: "cardtask.create",
  update: "cardtask.update",
  move: "cardtask.move",
  validate: "cardtask.validate",
  integrate: "cardtask.integrate",
};

const KANBAN_ACTIONS = Object.keys(KANBAN_ACTION_MAP) as [string, ...string[]];
const ONTOLOGY_ACTIONS = Object.keys(ONTOLOGY_ACTION_MAP) as [string, ...string[]];
const CARDTASK_ACTIONS = Object.keys(CARDTASK_ACTION_MAP) as [string, ...string[]];

/** Number of consolidated *.manage tools registered by registerConsolidatedTools. */
export const CORE_CONSOLIDATED_TOOL_COUNT = 3;

/** Number of direct core forwarders registered by registerCoreDirectTools. */
export const CORE_DIRECT_TOOL_COUNT = 20;

/** Total tools registered by registerCoreLeanTools (consolidated + direct). */
export const CORE_LEAN_TOOL_COUNT = CORE_CONSOLIDATED_TOOL_COUNT + CORE_DIRECT_TOOL_COUNT;

async function dispatchAction(
  client: CoreClient,
  family: string,
  actionMap: Readonly<Record<string, string>>,
  input: { workspace_id?: string; action: string; payload?: Record<string, unknown> },
): Promise<CallToolResult> {
  const target = actionMap[input.action];
  if (!target) {
    return unknownActionError(family, input.action);
  }
  const body: Record<string, unknown> = { ...(input.payload ?? {}) };
  if (input.workspace_id && body.workspace_id === undefined) {
    body.workspace_id = input.workspace_id;
  }
  return toResult(await client.callTool(target, body));
}

/** Registers kanban.manage, ontology.manage, and cardtask.manage on `server`. */
export function registerConsolidatedTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "kanban.manage",
    {
      description: "Run one Kanban board action for cards, sprints, or epics.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        action: z.enum(KANBAN_ACTIONS).describe("Kanban action name"),
        payload: z.record(z.string(), z.unknown()).optional().describe("Action request body"),
      },
    },
    async (input: { workspace_id?: string; action: string; payload?: Record<string, unknown> }) =>
      dispatchAction(client, "kanban", KANBAN_ACTION_MAP, input),
  );

  server.registerTool(
    "ontology.manage",
    {
      description: "Run one domain ontology action for nodes, edges, drift, or bootstrap.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        action: z.enum(ONTOLOGY_ACTIONS).describe("Ontology action name"),
        payload: z.record(z.string(), z.unknown()).optional().describe("Action request body"),
      },
    },
    async (input: { workspace_id?: string; action: string; payload?: Record<string, unknown> }) =>
      dispatchAction(client, "ontology", ONTOLOGY_ACTION_MAP, input),
  );

  server.registerTool(
    "cardtask.manage",
    {
      description: "Run one CardTask lifecycle action such as list, get, create, or move.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        action: z.enum(CARDTASK_ACTIONS).describe("CardTask action name"),
        payload: z.record(z.string(), z.unknown()).optional().describe("Action request body"),
      },
    },
    async (input: { workspace_id?: string; action: string; payload?: Record<string, unknown> }) =>
      dispatchAction(client, "cardtask", CARDTASK_ACTION_MAP, input),
  );
}

interface ForwardSpec {
  name: string;
  coreTool: string;
  method?: "GET" | "POST";
  description: string;
}

const CORE_FORWARDERS: readonly ForwardSpec[] = [
  { name: "file.read", coreTool: "file.read", description: "Read lines from a workspace file." },
  { name: "file.edit-lines", coreTool: "file.edit-lines", description: "Replace a line range in a workspace file." },
  { name: "file.create", coreTool: "file.create", description: "Create a new workspace file." },
  { name: "file.search", coreTool: "file.search", description: "Search text in workspace files." },
  { name: "domainmap.rag-search", coreTool: "domainmap.rag-search", description: "Search code entities with hybrid retrieval." },
  { name: "domainmap.where-is", coreTool: "domainmap.where-is", description: "Find where a code entity is defined." },
  { name: "domainmap.impact", coreTool: "domainmap.impact", description: "Compute code blast radius for one entity." },
  { name: "domainmap.analyze", coreTool: "domainmap.analyze", description: "Analyze workspace code into the domain map." },
  { name: "vault.search", coreTool: "vault.search", description: "Search documents in the obsidian vault." },
  { name: "vault.read-section", coreTool: "vault.read-section", description: "Read one section from a vault document." },
  { name: "vault.write-section", coreTool: "vault.write-section", description: "Write one section in a vault document." },
  { name: "workspace.kb-search", coreTool: "workspace.kb-search", description: "Search workspace knowledge base lessons." },
  { name: "workspace.kb-add", coreTool: "workspace.kb-add", description: "Add a workspace knowledge base entry." },
  { name: "workspace.tip-search", coreTool: "workspace.tip-search", description: "Search short workspace tips." },
  { name: "qa.ask", coreTool: "qa.ask", description: "Ask a blocking session question." },
  { name: "qa.decide", coreTool: "qa.decide", description: "Record a decision for a session question." },
  { name: "system.bash", coreTool: "workspace-bash", description: "Run a shell command through ukar-core." },
  { name: "healthcheck", coreTool: "healthcheck", method: "GET", description: "Check live health of ukar-core components." },
  { name: "context.failed-attempt-record", coreTool: "context.failed-attempt-record", description: "Record a failed attempt for a card or session and detect repeated failure loops." },
  { name: "context.compact-resume", coreTool: "context.compact-resume", description: "Build a compact post-compaction resume packet capped at 400 tokens with dead-end attempts." },
];

/** Registers the 20 direct core forwarders on `server`. */
export function registerCoreDirectTools(server: McpServer, client: CoreClient): void {
  for (const spec of CORE_FORWARDERS) {
    server.registerTool(
      spec.name,
      {
        description: spec.description,
        inputSchema: {
          workspace_id: z.string().optional().describe("Target workspace identifier"),
          args: z.record(z.string(), z.unknown()).optional().describe("Tool parameters passed to ukar-core"),
        },
      },
      async (input: { workspace_id?: string; args?: Record<string, unknown> }) => {
        if (spec.method === "GET") {
          return toResult(await client.callToolGet(spec.coreTool, {}));
        }
        const body: Record<string, unknown> = { ...(input.args ?? {}) };
        if (input.workspace_id && body.workspace_id === undefined) {
          body.workspace_id = input.workspace_id;
        }
        return toResult(await client.callTool(spec.coreTool, body));
      },
    );
  }
}

/** Registers the 3 consolidated tools plus 20 direct core forwarders. */
export function registerCoreLeanTools(server: McpServer, client: CoreClient): void {
  registerConsolidatedTools(server, client);
  registerCoreDirectTools(server, client);
}
