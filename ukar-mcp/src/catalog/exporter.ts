/**
 * Build-time MCP catalog exporter (CD-MCP-01).
 *
 * Exports all nine profiles, base JSON schemas, declarative dispatch rules,
 * front-door instructions, resources, templates, and SDLC prompts into a
 * deterministic JSON document embedded by ukar-core.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { z } from "zod";
import { type CoreClient } from "../coreClient.js";
import { HOT_PARAM_TOOLS } from "../policy/toolCall.js";
import { type Profile, registerProfile, SERVER_NAMES } from "../profiles.js";
import { PROMPT_SPECS } from "../prompts/sdlc-prompts.js";
import { AGENTS_DOC } from "../resources/agents-doc.js";
import { DESIGN_INVARIANTS_DOC } from "../resources/design-invariants-doc.js";
import { FRONTDOOR_INSTRUCTIONS } from "../resources/frontdoor-kernel.js";
import { OUTPUT_POLICY_DOC } from "../resources/output-policy-doc.js";
import { PLAYBOOK_DOCS, PRINCIPLE_DOCS } from "../resources/playbooks-doc.js";
import { REASONING_DOC } from "../resources/reasoning-doc.js";
import { WORKER_CONTRACT_DOC } from "../resources/worker-contract-doc.js";
import { UKAR_MODE_DOC } from "../resources/ukar-mode-doc.js";

export const CATALOG_SCHEMA_VERSION = 1;
export const CATALOG_SERVER_VERSION = "1.21.0";

export const ALL_PROFILES: readonly Profile[] = [
  "code",
  "infra",
  "data",
  "kanban",
  "workspace",
  "system",
  "security",
  "core",
  "all",
];

export type DispatchKind = "post" | "get" | "action_map" | "unwrap_args";

export interface DispatchSpec {
  kind: DispatchKind;
  endpoint?: string;
  header_from_field?: Record<string, string>;
  rename_fields?: Record<string, string>;
  allow_fields?: string[];
  defaults?: Record<string, unknown>;
  omit_blank_fields?: string[];
  fixed_empty_body?: boolean;
  query_fields?: string[];
  query_priority?: string[];
  action_map?: Record<string, string>;
  unwrap_field?: string;
}

export interface ToolDef {
  name: string;
  description: string;
  input_schema: Record<string, unknown>;
  dispatch: DispatchSpec;
}

export interface ResourceDef {
  uri: string;
  name: string;
  title: string;
  description: string;
  mime_type: string;
  text: string;
}

export interface ResourceTemplateDef {
  name: string;
  uri_template: string;
  title: string;
  description: string;
  mime_type: string;
}

export interface PromptArgDef {
  name: string;
  description: string;
  required: boolean;
}

export interface PromptDef {
  name: string;
  title: string;
  description: string;
  playbook_type: string;
  require_card: boolean;
  steps: string[];
  arguments: PromptArgDef[];
}

export interface McpCatalog {
  schema_version: number;
  server_version: string;
  instructions: string;
  server_names: Record<string, string>;
  hot_param_tools: string[];
  profiles: Record<string, string[]>;
  tools: Record<string, ToolDef>;
  profile_overrides: Record<string, Record<string, ToolDef>>;
  static_resources: ResourceDef[];
  playbooks: Record<string, string>;
  principles: Record<string, string>;
  resource_templates: ResourceTemplateDef[];
  prompts: PromptDef[];
}

const KANBAN_ACTION_MAP: Record<string, string> = {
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

const ONTOLOGY_ACTION_MAP: Record<string, string> = {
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

const CARDTASK_ACTION_MAP: Record<string, string> = {
  list: "cardtask.list",
  get: "cardtask.get",
  create: "cardtask.create",
  update: "cardtask.update",
  move: "cardtask.move",
  validate: "cardtask.validate",
  integrate: "cardtask.integrate",
};

const CORE_UNWRAP_TOOLS = new Set<string>([
  "file.read",
  "file.edit-lines",
  "file.create",
  "file.search",
  "domainmap.rag-search",
  "domainmap.where-is",
  "domainmap.impact",
  "domainmap.analyze",
  "vault.search",
  "vault.read-section",
  "vault.write-section",
  "workspace.kb-search",
  "workspace.kb-add",
  "workspace.tip-search",
  "qa.ask",
  "qa.decide",
  "system.bash",
  "healthcheck",
  "context.failed-attempt-record",
  "context.compact-resume",
]);

const SHARED_DISPATCH_OVERRIDES: Record<string, DispatchSpec> = {
  // Endpoint renames
  "task.submit": { kind: "post", endpoint: "a2a.task.send" },
  "task.get": { kind: "post", endpoint: "a2a.task.get" },
  "task.message": { kind: "post", endpoint: "a2a.task.message" },
  "task.cancel": { kind: "post", endpoint: "a2a.task.cancel" },
  "system.bash-async": { kind: "post", endpoint: "workspace.bash-async" },
  "system.bash-status": { kind: "post", endpoint: "workspace.bash-status" },
  "system.bash-output": { kind: "post", endpoint: "workspace.bash-output" },
  "system.bash-cancel": { kind: "post", endpoint: "workspace.bash-cancel" },
  "system.bash-list": { kind: "post", endpoint: "workspace.bash-list" },
  "system.bash": { kind: "post", endpoint: "workspace-bash" },

  // GET endpoints
  "agent.list": { kind: "get", endpoint: "agent.list", query_priority: ["capability", "status", "role"] },
  "agent.profile": { kind: "get", endpoint: "agent.profile", query_fields: ["id"] },
  "agent.status": { kind: "get", endpoint: "agent.status", query_fields: ["work_item_id"] },
  "agent.config.validate": { kind: "get", endpoint: "agent.config.validate", query_fields: [] },
  "agent.roster": { kind: "get", endpoint: "agent.roster", query_fields: [] },
  "agent.instances-list": { kind: "get", endpoint: "agent.instances-list", query_fields: [] },
  "squad.status": { kind: "get", endpoint: "squad.status", query_fields: ["squad_id"] },
  "workspace.get-git-context": { kind: "get", endpoint: "workspace.get-git-context", query_fields: ["session_id"] },
  "recovery-mode.status": { kind: "get", endpoint: "recovery-mode.status", query_fields: [] },
  "oracle.stale-report": { kind: "get", endpoint: "oracle.stale-report", query_fields: [] },
  "oracle.guide-factory-list": { kind: "get", endpoint: "oracle.guide-factory-list", query_fields: ["status"] },
  "swarm.status": { kind: "get", endpoint: "swarm.status", query_fields: ["workerId"] },
  "swarm.run-status": { kind: "get", endpoint: "swarm.run-status", query_fields: [] },
  "workspace.list": { kind: "get", endpoint: "workspace.list", query_fields: ["status"] },
  "workspace.resolve": { kind: "get", endpoint: "workspace.resolve", query_fields: ["q"] },
  "context.session-list": { kind: "get", endpoint: "context.session-list", query_fields: ["workspaceId"] },
  "context.search": { kind: "get", endpoint: "context.search", query_fields: ["workspaceId", "q", "noteType", "tags"] },
  healthcheck: { kind: "get", endpoint: "healthcheck", query_fields: [] },

  // Custom header and body adapters
  "agent.health": {
    kind: "post",
    endpoint: "agent.health",
    header_from_field: { instance_id: "X-Agent-Instance-ID" },
    allow_fields: ["load", "registration_token"],
  },
  "workspace.get-context": {
    kind: "post",
    endpoint: "workspace.get-context",
    rename_fields: { workspace_id: "id" },
  },
  "workspace.set-context": {
    kind: "post",
    endpoint: "workspace.set-context",
    rename_fields: { workspace_id: "id" },
  },
  "ref.read": {
    kind: "post",
    endpoint: "ref.read",
    defaults: { offset: 0, limit: 120 },
  },
  "doc.summarize": {
    kind: "post",
    endpoint: "doc.summarize",
    allow_fields: ["target", "type", "need"],
    omit_blank_fields: ["need"],
  },
  "memory.audit": {
    kind: "post",
    endpoint: "memory.audit",
    allow_fields: ["verify"],
  },
  "memory.index-rebuild": {
    kind: "post",
    endpoint: "memory.index-rebuild",
    allow_fields: ["confirm", "min_top3", "max_drop"],
  },
  "workspace.set-git-context": {
    kind: "post",
    endpoint: "workspace.set-git-context",
    allow_fields: ["session_id", "workspace_id"],
    defaults: { workspace_id: "" },
  },
  "workspace.resolve-path": {
    kind: "post",
    endpoint: "workspace.resolve-path",
    allow_fields: ["path", "session_id", "card_workspace_id", "rag_hits"],
    defaults: { session_id: "", card_workspace_id: "", rag_hits: [] },
  },
  bootstrap: { kind: "post", endpoint: "bootstrap", fixed_empty_body: true },
  "oracle.tool-error-report": { kind: "post", endpoint: "oracle.tool-error-report", fixed_empty_body: true },
};

const CORE_DISPATCH_OVERRIDES: Record<string, DispatchSpec> = {
  "kanban.manage": { kind: "action_map", action_map: KANBAN_ACTION_MAP },
  "ontology.manage": { kind: "action_map", action_map: ONTOLOGY_ACTION_MAP },
  "cardtask.manage": { kind: "action_map", action_map: CARDTASK_ACTION_MAP },
};

function dispatchFor(profile: Profile, name: string): DispatchSpec {
  if (profile === "core") {
    const special = CORE_DISPATCH_OVERRIDES[name];
    if (special) return structuredClone(special);
    if (name === "system.bash") {
      return { kind: "unwrap_args", endpoint: "workspace-bash", unwrap_field: "args" };
    }
    if (name === "healthcheck") {
      return { kind: "get", endpoint: "healthcheck", query_fields: [] };
    }
    if (CORE_UNWRAP_TOOLS.has(name)) {
      return { kind: "unwrap_args", endpoint: name, unwrap_field: "args" };
    }
  }
  const shared = SHARED_DISPATCH_OVERRIDES[name];
  if (shared) return structuredClone(shared);
  return { kind: "post", endpoint: name };
}

function toJsonSchema(inputSchema: unknown): Record<string, unknown> {
  let obj: z.ZodType;
  if (!inputSchema) {
    obj = z.object({});
  } else if (typeof inputSchema === "object" && "_zod" in (inputSchema as Record<string, unknown>)) {
    obj = inputSchema as z.ZodType;
  } else {
    obj = z.object(inputSchema as z.ZodRawShape);
  }
  const out = z.toJSONSchema(obj, { unrepresentable: "any" }) as Record<string, unknown>;
  delete out.$schema;
  if (out.type !== "object") {
    throw new Error(`Expected object JSON schema, got ${String(out.type)}`);
  }
  return out;
}

function sortDeep(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sortDeep);
  if (value !== null && typeof value === "object") {
    const sorted: Record<string, unknown> = {};
    for (const k of Object.keys(value as Record<string, unknown>).sort()) {
      const v = (value as Record<string, unknown>)[k];
      if (v !== undefined) sorted[k] = sortDeep(v);
    }
    return sorted;
  }
  return value;
}

function buildStaticResources(): ResourceDef[] {
  return [
    {
      uri: "ukar://agents",
      name: "ukar-agents",
      title: "UKAR agent guide",
      description: "Canonical UKAR governance, MCP topology, kanban lifecycle and guardrails (on-demand depth).",
      mime_type: "text/markdown",
      text: AGENTS_DOC,
    },
    {
      uri: "ukar://reasoning",
      name: "ukar-reasoning",
      title: "UKAR reasoning methodology",
      description: "Meta-cognitive reasoning method: decompose, solve with confidence, verify, synthesize, reflect.",
      mime_type: "text/plain",
      text: REASONING_DOC,
    },
    {
      uri: "ukar://design-invariants",
      name: "ukar-design-invariants",
      title: "UKAR design invariants",
      description: "Deep module, change amplification, broken window, tactical/strategic, cognitive load — apply on every structural decision.",
      mime_type: "text/plain",
      text: DESIGN_INVARIANTS_DOC,
    },
    {
      uri: "ukar://output-policy",
      name: "ukar-output-policy",
      title: "UKAR output policy",
      description: "Comment style, design invariants, and validation checklist — apply on every coding task.",
      mime_type: "text/plain",
      text: OUTPUT_POLICY_DOC,
    },
    {
      uri: "ukar://worker-contract",
      name: "ukar-worker-contract",
      title: "UKAR worker contract",
      description: "Immutable worker rules for reversible autonomy, scope discipline, measured evidence, and premise checks.",
      mime_type: "text/markdown",
      text: WORKER_CONTRACT_DOC,
    },
    {
      uri: "ukar://ukar-mode",
      name: "ukar-mode",
      title: "UKAR mode task router",
      description: "Compact routing table mapping task intents to playbooks, principles, and worker rules.",
      mime_type: "text/markdown",
      text: UKAR_MODE_DOC,
    },
  ];
}

function buildResourceTemplates(): ResourceTemplateDef[] {
  return [
    {
      name: "agent-context-epic",
      uri_template: "ukar://{workspace_id}/agent-context/epic/{epic_id}",
      title: "Epic agent-context",
      description: "Epic-level EpicAgentProfile working context (skills/learnings/dos/donts) — workspace-scoped, group-authorized.",
      mime_type: "application/json",
    },
    {
      name: "agent-context-card",
      uri_template: "ukar://{workspace_id}/agent-context/card/{card_id}",
      title: "Card agent-context",
      description: "Merged epic+card working context plus the card's recorded artifact ledger — workspace-scoped, group-authorized.",
      mime_type: "application/json",
    },
    {
      name: "ukar-playbooks",
      uri_template: "ukar://playbooks/{type}",
      title: "UKAR task-typed SDLC playbook",
      description: "On-demand step checklist for a card work type.",
      mime_type: "text/markdown",
    },
    {
      name: "ukar-principles",
      uri_template: "ukar://principles/{id}",
      title: "UKAR atomic engineering principle",
      description: "On-demand principle rule with decision citation expectation.",
      mime_type: "text/markdown",
    },
  ];
}

function buildPrompts(): PromptDef[] {
  return PROMPT_SPECS.map((spec) => ({
    name: spec.name,
    title: spec.title,
    description: spec.description,
    playbook_type: spec.playbookType,
    require_card: spec.requireCard,
    steps: [...spec.steps],
    arguments: [
      {
        name: "card_id",
        description: spec.requireCard
          ? "Target kanban card ID (e.g. CD-SWARM-04)"
          : "Optional active kanban card ID",
        required: spec.requireCard,
      },
      {
        name: "workspace_id",
        description: "Target workspace ID",
        required: false,
      },
    ],
  }));
}

/** Builds the complete deterministic MCP catalog across all nine profiles. */
export function buildCatalog(): McpCatalog {
  const profiles: Record<string, string[]> = {};
  const tools: Record<string, ToolDef> = {};
  const profileOverrides: Record<string, Record<string, ToolDef>> = {};
  const dummyClient = {} as CoreClient;

  for (const profile of ALL_PROFILES) {
    const names: string[] = [];
    const seen = new Set<string>();
    const recorder = {
      registerTool: (name: string, config: { description?: string; inputSchema?: unknown }) => {
        if (seen.has(name)) {
          throw new Error(`Duplicate tool ${name} in profile ${profile}`);
        }
        seen.add(name);
        names.push(name);
        const def: ToolDef = {
          name,
          description: config.description ?? "",
          input_schema: toJsonSchema(config.inputSchema),
          dispatch: dispatchFor(profile, name),
        };
        if (profile === "core" && (CORE_DISPATCH_OVERRIDES[name] || CORE_UNWRAP_TOOLS.has(name))) {
          profileOverrides.core ??= {};
          profileOverrides.core[name] = def;
          return;
        }
        const existing = tools[name];
        if (!existing) {
          tools[name] = def;
          return;
        }
        const same = JSON.stringify(sortDeep(existing)) === JSON.stringify(sortDeep(def));
        if (!same) {
          profileOverrides[profile] ??= {};
          profileOverrides[profile][name] = def;
        }
      },
    };
    registerProfile(recorder as unknown as McpServer, dummyClient, profile);
    profiles[profile] = names.sort();
  }

  return sortDeep({
    schema_version: CATALOG_SCHEMA_VERSION,
    server_version: CATALOG_SERVER_VERSION,
    instructions: FRONTDOOR_INSTRUCTIONS,
    server_names: { ...SERVER_NAMES },
    hot_param_tools: [...HOT_PARAM_TOOLS].sort(),
    profiles,
    tools,
    profile_overrides: profileOverrides,
    static_resources: buildStaticResources(),
    playbooks: { ...PLAYBOOK_DOCS },
    principles: { ...PRINCIPLE_DOCS },
    resource_templates: buildResourceTemplates(),
    prompts: buildPrompts(),
  }) as McpCatalog;
}

/** Serializes the catalog into canonical, deterministic JSON text. */
export function serializeCatalog(catalog: McpCatalog = buildCatalog()): string {
  return `${JSON.stringify(sortDeep(catalog), null, 2)}\n`;
}

/** Reference dispatch interpreter mirrored by Go catalog.BuildHTTPRequest. */
export interface SimulatedRequest {
  method: "GET" | "POST";
  endpoint: string;
  headers: Record<string, string>;
  body: Record<string, unknown>;
}

export function simulateDispatch(
  spec: DispatchSpec,
  rawInput: Record<string, unknown>,
): SimulatedRequest {
  const headers: Record<string, string> = {};

  if (spec.kind === "action_map") {
    const action = typeof rawInput.action === "string" ? rawInput.action : "";
    const endpoint = spec.action_map?.[action];
    if (!endpoint) throw new Error(`Unsupported action: ${action}`);
    const payload =
      rawInput.payload && typeof rawInput.payload === "object" && !Array.isArray(rawInput.payload)
        ? (rawInput.payload as Record<string, unknown>)
        : {};
    const body: Record<string, unknown> = { ...payload };
    if (typeof rawInput.workspace_id === "string" && rawInput.workspace_id !== "" && body.workspace_id === undefined) {
      body.workspace_id = rawInput.workspace_id;
    }
    return { method: "POST", endpoint, headers, body };
  }

  if (spec.kind === "unwrap_args") {
    const field = spec.unwrap_field ?? "args";
    const inner =
      rawInput[field] && typeof rawInput[field] === "object" && !Array.isArray(rawInput[field])
        ? (rawInput[field] as Record<string, unknown>)
        : {};
    const body: Record<string, unknown> = { ...inner };
    if (typeof rawInput.workspace_id === "string" && rawInput.workspace_id !== "" && body.workspace_id === undefined) {
      body.workspace_id = rawInput.workspace_id;
    }
    return { method: "POST", endpoint: spec.endpoint ?? "", headers, body };
  }

  if (spec.kind === "get") {
    const params: Record<string, unknown> = {};
    if (spec.query_priority) {
      for (const k of spec.query_priority) {
        if (typeof rawInput[k] === "string") {
          params[k] = rawInput[k];
          break;
        }
      }
    } else if (spec.query_fields) {
      for (const k of spec.query_fields) {
        if (rawInput[k] !== undefined) params[k] = String(rawInput[k]);
      }
    }
    return { method: "GET", endpoint: spec.endpoint ?? "", headers, body: params };
  }

  if (spec.fixed_empty_body) {
    return { method: "POST", endpoint: spec.endpoint ?? "", headers, body: {} };
  }

  if (spec.header_from_field) {
    for (const [field, hdr] of Object.entries(spec.header_from_field)) {
      headers[hdr] = typeof rawInput[field] === "string" ? (rawInput[field] as string) : "";
    }
  }

  let body: Record<string, unknown> = {};
  if (spec.allow_fields) {
    for (const k of spec.allow_fields) {
      if (rawInput[k] !== undefined) body[k] = rawInput[k];
    }
  } else {
    body = { ...rawInput };
  }

  if (spec.rename_fields) {
    for (const [from, to] of Object.entries(spec.rename_fields)) {
      if (from in body) {
        body[to] = body[from];
        delete body[from];
      }
    }
  }

  if (spec.defaults) {
    for (const [k, v] of Object.entries(spec.defaults)) {
      if (body[k] === undefined) body[k] = structuredClone(v);
    }
  }

  if (spec.omit_blank_fields) {
    for (const k of spec.omit_blank_fields) {
      if (typeof body[k] === "string" && (body[k] as string).trim() === "") {
        delete body[k];
      }
    }
  }

  return { method: "POST", endpoint: spec.endpoint ?? "", headers, body };
}
