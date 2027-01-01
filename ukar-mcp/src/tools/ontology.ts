// Domain ontology MCP tools (EP-ONTO-01 / CD-ONTO-03).
// Exposes ontology.node-upsert, ontology.edge-link, ontology.lineage, ontology.query, and ontology.summary.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerOntologyTools. */
export const ONTOLOGY_TOOL_COUNT = 12;

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

const NODE_KINDS = [
  "objective",
  "problem",
  "capability",
  "business_rule",
  "invariant",
  "decision",
  "constraint",
] as const;

const ENDPOINT_KINDS = [
  "ontology",
  "code_entity",
  "icg_entity",
  "kanban_epic",
  "kanban_card",
  "cardtask",
  "vault_doc",
  "tla_spec",
] as const;

const RELATION_KINDS = [
  "motivated_by",
  "decomposes_into",
  "protects",
  "mitigates",
  "conflicts_with",
  "constrains",
  "supersedes",
  "resolves",
  "realized_by",
  "enforced_by",
  "verified_by",
  "governed_by",
  "addresses",
  "deployed_on",
  "reads_datastore",
  "reads_secret",
  "exposes_endpoint",
] as const;

const STATUSES = ["planned", "proposed", "implemented", "verified", "drifted", "deprecated"] as const;
const CRITICALITIES = ["low", "medium", "high", "critical"] as const;
const PROVENANCES = ["authored", "extracted_ast", "extracted_sdd", "verified_test", "verified_tla", "inferred_llm"] as const;

export function registerOntologyTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "ontology.node-upsert",
    {
      description:
        "Create or update a domain ontology node in a workspace. " +
        "Nodes model objectives, problems, capabilities, business rules, invariants, decisions, and constraints.",
      inputSchema: {
        id: z.string().min(1).describe("Stable identifier for the ontology node"),
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        kind: z.enum(NODE_KINDS).describe("Ontology node class"),
        title: z.string().min(1).describe("Short human-readable node title"),
        description: z.string().optional().describe("Detailed statement of intent, rule, or decision"),
        status: z.enum(STATUSES).optional().describe("Lifecycle status of the node"),
        criticality: z.enum(CRITICALITIES).optional().describe("Impact severity level"),
        owner: z.string().optional().describe("Owning team or bounded context"),
        metadata: z.record(z.string(), z.string()).optional().describe("Extra key-value annotations"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.node-upsert", input)),
  );

  server.registerTool(
    "ontology.edge-link",
    {
      description:
        "Create or update a typed relation edge between two ontology or artifact endpoints. " +
        "The service validates the link against the domain TBox rules before saving.",
      inputSchema: {
        id: z.string().optional().describe("Optional stable edge identifier"),
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        from_kind: z.enum(ENDPOINT_KINDS).describe("Source endpoint layer kind"),
        from_id: z.string().min(1).describe("Source endpoint identifier"),
        to_kind: z.enum(ENDPOINT_KINDS).describe("Target endpoint layer kind"),
        to_id: z.string().min(1).describe("Target endpoint identifier"),
        kind: z.enum(RELATION_KINDS).describe("Semantic relation type"),
        status: z.enum(STATUSES).optional().describe("Lifecycle status of the link"),
        provenance: z.enum(PROVENANCES).optional().describe("Source of evidence for the link"),
        confidence: z.number().min(0).max(1).optional().describe("Confidence score between zero and one"),
        evidence_ref: z.string().optional().describe("File path, line number, or card reference"),
        target_hash: z.string().optional().describe("Content hash of the target artifact"),
        metadata: z.record(z.string(), z.string()).optional().describe("Extra key-value annotations"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.edge-link", input)),
  );

  server.registerTool(
    "ontology.lineage",
    {
      description:
        "Traverse upstream or downstream ontology links from a root node or artifact. " +
        "Returns traversed edges and hydrated ontology nodes inside the workspace.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        root_kind: z.enum(ENDPOINT_KINDS).optional().describe("Layer kind of the root endpoint"),
        root_id: z.string().min(1).describe("Identifier of the root endpoint"),
        direction: z.enum(["downstream", "upstream", "both"]).optional().describe("Traversal direction from the root"),
        max_depth: z.number().int().min(1).max(8).optional().describe("Maximum hop depth between one and eight"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.lineage", input)),
  );

  server.registerTool(
    "ontology.query",
    {
      description:
        "List domain ontology nodes inside a workspace. " +
        "Filter results by node class, lifecycle status, criticality, or text query.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        kind: z.enum(NODE_KINDS).optional().describe("Filter by ontology node class"),
        status: z.enum(STATUSES).optional().describe("Filter by lifecycle status"),
        criticality: z.enum(CRITICALITIES).optional().describe("Filter by criticality level"),
        query: z.string().optional().describe("Case-insensitive text filter on identifier, title, and description"),
        limit: z.number().int().positive().optional().describe("Maximum number of nodes to return"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.query", input)),
  );

  server.registerTool(
    "ontology.summary",
    {
      description:
        "Return aggregate counts of ontology nodes, relation edges, and drifted links for a workspace.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.summary", input)),
  );

  server.registerTool(
    "ontology.drift-list",
    {
      description:
        "List ontology edges currently marked drifted after code hash changes.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.drift-list", input)),
  );

  server.registerTool(
    "ontology.bootstrap",
    {
      description:
        "Mine epics, cards, KB entries, ADRs, and specs into onto_nodes deterministically.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.bootstrap", input)),
  );

  server.registerTool(
    "ontology.quarantine-promote",
    {
      description:
        "List, promote, merge, or reject quarantined LLM ontology proposals with audit metadata.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        action: z.enum(["list", "promote", "reject"]).optional().describe("Quarantine action to run"),
        node_id: z.string().optional().describe("Proposed node identifier"),
        actor: z.string().optional().describe("Actor recording the decision"),
        target_merge_id: z.string().optional().describe("Optional canonical node ID for merge"),
        reason: z.string().optional().describe("Rejection reason"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.quarantine-promote", input)),
  );

  server.registerTool(
    "ontology.mine",
    {
      description:
        "Mine unmapped DomainMap modules with local inference and store proposals in quarantine.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        module: z.string().optional().describe("Optional module filter substring"),
        max_modules: z.number().int().min(1).max(8).optional().describe("Maximum modules to scan"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.mine", input)),
  );

  server.registerTool(
    "ontology.brief",
    {
      description:
        "Return a compact ontology knowledge brief of rules, invariants, decisions, drift, and tests.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        target: z.string().optional().describe("Symbol FQN, file path, module, card ID, or epic ID"),
        target_kind: z.enum(ENDPOINT_KINDS).optional().describe("Optional layer kind for target"),
        max_tokens: z.number().int().min(50).max(500).optional().describe("Maximum summary token budget"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.brief", input)),
  );

  server.registerTool(
    "ontology.edges-verify",
    {
      description:
        "Verify ontology edges deterministically against DomainMap content hashes, roles, and workspace file SHA-256.",
      inputSchema: {
        workspace_id: z.string().optional().describe("Target workspace identifier"),
        dry_run: z.boolean().optional().describe("Report outcomes without mutating edges"),
        include_implemented: z
          .boolean()
          .optional()
          .describe("Also verify implemented edges in addition to proposed and verified"),
        node_id: z.string().optional().describe("Optional source ontology node ID to scope verification"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.edges-verify", input)),
  );

  server.registerTool(
    "ontology.edge-unlink",
    {
      description:
        "Delete an ontology edge by workspace_id and edge id. Returns 404 if the edge does not exist.",
      inputSchema: {
        id: z.string().min(1).describe("Identifier of the ontology edge to delete"),
        workspace_id: z.string().optional().describe("Target workspace identifier"),
      },
    },
    async (input): Promise<CallToolResult> =>
      toResult(await client.callTool("ontology.edge-unlink", input)),
  );
}
