/**
 * MCP server factory for ukar-mcp.
 *
 * Creates and configures an McpServer for a given profile (EP-005 multi-MCP
 * split). Zero business logic lives here — tool defs are in src/tools/ and the
 * profile→tool-group mapping is in src/profiles.ts.
 */

import { fileURLToPath } from "node:url";
import { McpServer, ResourceTemplate } from "@modelcontextprotocol/sdk/server/mcp.js";
import { RootsListChangedNotificationSchema } from "@modelcontextprotocol/sdk/types.js";
import { withCallerContext } from "./callerContext.js";
import { type CoreClient } from "./coreClient.js";
import { type Profile, registerProfile, SERVER_NAMES } from "./profiles.js";
import { currentProfile } from "./policy/profile.js";
import { withToolPolicy } from "./policy/toolCall.js";
import { AGENTS_DOC } from "./resources/agents-doc.js";
import { DESIGN_INVARIANTS_DOC } from "./resources/design-invariants-doc.js";
import { OUTPUT_POLICY_DOC } from "./resources/output-policy-doc.js";
import { REASONING_DOC } from "./resources/reasoning-doc.js";
import { WORKER_CONTRACT_DOC } from "./resources/worker-contract-doc.js";
import { UKAR_MODE_DOC } from "./resources/ukar-mode-doc.js";
import { registerAgentContextResources } from "./resources/agent-context.js";
import { FRONTDOOR_INSTRUCTIONS } from "./resources/frontdoor-kernel.js";
import { getPlaybookDoc, getPrincipleDoc, PRINCIPLE_DOCS, WORK_TYPES } from "./resources/playbooks-doc.js";
import { registerSdlcPrompts } from "./prompts/sdlc-prompts.js";

/** Version reported to MCP clients during initialisation. */
const SERVER_VERSION = "1.16.1";

function fileUriToPath(uri: string): string | null {
  if (!uri.startsWith("file://")) return null;
  try {
    return fileURLToPath(uri);
  } catch {
    return null;
  }
}

/**
 * Builds and returns a fully-configured McpServer for `profile`.
 *
 * @param client  - CoreClient used to forward all tool calls.
 * @param profile - Tool profile to expose; defaults to "all" (back-compat).
 */
export function createServer(client: CoreClient, profile: Profile = "all"): McpServer {
  const server = new McpServer(
    {
      name: SERVER_NAMES[profile],
      version: SERVER_VERSION,
    },
    {
      instructions: FRONTDOOR_INSTRUCTIONS,
    },
  );

  // Before the tools register: each callback then runs in its own call's caller
  // context (the OpenCode conversation id), which the core client reads.
  withCallerContext(server);
  // Same contract: the tool-call context of the output policy; hot-tool params unless legacy/off.
  const setting = currentProfile();
  withToolPolicy(server, { extendSchemas: setting === "lean" || setting === "auto" });
  registerProfile(server, client, profile);

  // Canonical UKAR agent guide, read on demand via ReadMcpResourceTool (CD-668).
  server.registerResource(
    "ukar-agents",
    "ukar://agents",
    {
      title: "UKAR agent guide",
      description:
        "Canonical UKAR governance, MCP topology, kanban lifecycle and guardrails (on-demand depth).",
      mimeType: "text/markdown",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/markdown", text: AGENTS_DOC }],
    }),
  );

  // Canonical meta-cognitive reasoning methodology, read on demand (CD-724).
  server.registerResource(
    "ukar-reasoning",
    "ukar://reasoning",
    {
      title: "UKAR reasoning methodology",
      description:
        "Meta-cognitive reasoning method: decompose, solve with confidence, verify, synthesize, reflect.",
      mimeType: "text/plain",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/plain", text: REASONING_DOC }],
    }),
  );

  // Canonical design invariants vocabulary, read on demand (CD-891/892).
  server.registerResource(
    "ukar-design-invariants",
    "ukar://design-invariants",
    {
      title: "UKAR design invariants",
      description:
        "Deep module, change amplification, broken window, tactical/strategic, cognitive load — apply on every structural decision.",
      mimeType: "text/plain",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/plain", text: DESIGN_INVARIANTS_DOC }],
    }),
  );

  // Canonical output policy for all coding tasks, read on demand (CD-886/892).
  server.registerResource(
    "ukar-output-policy",
    "ukar://output-policy",
    {
      title: "UKAR output policy",
      description:
        "Comment style, design invariants, and validation checklist — apply on every coding task.",
      mimeType: "text/plain",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/plain", text: OUTPUT_POLICY_DOC }],
    }),
  );

  // Immutable worker contract served on demand across all MCP transports (CD-HOS-01).
  server.registerResource(
    "ukar-worker-contract",
    "ukar://worker-contract",
    {
      title: "UKAR worker contract",
      description:
        "Immutable worker rules for reversible autonomy, scope discipline, measured evidence, and premise checks.",
      mimeType: "text/markdown",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/markdown", text: WORKER_CONTRACT_DOC }],
    }),
  );

  // Compact task router served on demand across all MCP transports (CD-HOS-03).
  server.registerResource(
    "ukar-mode",
    "ukar://ukar-mode",
    {
      title: "UKAR mode task router",
      description: "Compact routing table mapping task intents to playbooks, principles, and worker rules.",
      mimeType: "text/markdown",
    },
    async (uri) => ({
      contents: [{ uri: uri.href, mimeType: "text/markdown", text: UKAR_MODE_DOC }],
    }),
  );

  // CD-AGENT-CONTEXT-RESOURCE: ukar://{workspace_id}/agent-context/{epic,card}/{id}
  registerAgentContextResources(server, client);

  // CD-SWARM-05: on-demand task-typed playbooks and atomic principles.
  server.registerResource(
    "ukar-playbooks",
    new ResourceTemplate("ukar://playbooks/{type}", {
      list: async () => ({
        resources: WORK_TYPES.map((t) => ({
          uri: `ukar://playbooks/${t}`,
          name: `playbook-${t}`,
          mimeType: "text/markdown",
        })),
      }),
    }),
    {
      title: "UKAR task-typed SDLC playbook",
      description: "On-demand step checklist for a card work type.",
      mimeType: "text/markdown",
    },
    async (uri, vars) => {
      const raw = Array.isArray(vars.type) ? vars.type[0] : String(vars.type ?? "");
      const doc = getPlaybookDoc(raw) ?? `Unknown playbook type: ${raw}. Valid: ${WORK_TYPES.join(", ")}.`;
      return { contents: [{ uri: uri.href, mimeType: "text/markdown", text: doc }] };
    },
  );

  server.registerResource(
    "ukar-principles",
    new ResourceTemplate("ukar://principles/{id}", {
      list: async () => ({
        resources: Object.keys(PRINCIPLE_DOCS).map((id) => ({
          uri: `ukar://principles/${id}`,
          name: `principle-${id}`,
          mimeType: "text/markdown",
        })),
      }),
    }),
    {
      title: "UKAR atomic engineering principle",
      description: "On-demand principle rule with decision citation expectation.",
      mimeType: "text/markdown",
    },
    async (uri, vars) => {
      const raw = Array.isArray(vars.id) ? vars.id[0] : String(vars.id ?? "");
      const doc = getPrincipleDoc(raw) ?? `Unknown principle id: ${raw}. Valid: ${Object.keys(PRINCIPLE_DOCS).join(", ")}.`;
      return { contents: [{ uri: uri.href, mimeType: "text/markdown", text: doc }] };
    },
  );

  // CD-SWARM-04: seven stage-specific SDLC MCP prompts.
  registerSdlcPrompts(server, client);

  if (typeof client.setRootsProvider === "function") {
    client.setRootsProvider(async () => {
      if (!server.server.getClientCapabilities()?.roots) return [];
      const res = await server.server.listRoots();
      const paths: string[] = [];
      for (const root of res.roots) {
        const path = fileUriToPath(root.uri);
        if (path) paths.push(path);
      }
      return paths;
    });
  }

  if (typeof client.invalidateWorkspace === "function" && typeof server.server?.setNotificationHandler === "function") {
    server.server.setNotificationHandler(RootsListChangedNotificationSchema, () => {
      client.invalidateWorkspace();
    });
  }

  return server;
}
