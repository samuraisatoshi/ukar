/**
 * SDLC stage MCP prompts registered on every ukar-mcp server profile (CD-SWARM-04).
 *
 * Prompts load concise, stage-specific ASD-STE100 instructions bound to the
 * target card, workspace, playbook resource, and optional live next-step summary.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { GetPromptResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";

export const SDLC_PROMPT_NAMES = [
  "ukar-mode",
  "ukar-start-card",
  "ukar-groom",
  "ukar-bugfix",
  "ukar-feature",
  "ukar-refactor",
  "ukar-review-gate",
  "ukar-handoff",
  "ukar-frame",
  "ukar-unslop",
] as const;

export type SdlcPromptName = (typeof SDLC_PROMPT_NAMES)[number];

interface PromptSpec {
  name: SdlcPromptName;
  title: string;
  description: string;
  playbookType: string;
  requireCard: boolean;
  steps: string[];
}

export const PROMPT_SPECS: PromptSpec[] = [
  {
    name: "ukar-mode",
    title: "UKAR Mode Router",
    description: "Route any task to its matching playbook, atomic principles, worker contract, and pre-PR gate.",
    playbookType: "feature",
    requireCard: false,
    steps: [
      "Read ukar://ukar-mode and ukar://worker-contract before making changes.",
      "Call kanban_next-step before any file edit and confirm an active cardtask is doing.",
      "Load only the matched ukar://playbooks/{type} and ukar://principles/{id} resources.",
      "Apply the pre-PR unslop/no-comments gate in ukar://output-policy before committing.",
    ],
  },
  {
    name: "ukar-start-card",
    title: "UKAR Start Card",
    description: "Begin work on a kanban card with next-step checks, ontology context, and cardtask dispatch.",
    playbookType: "feature",
    requireCard: true,
    steps: [
      "Call kanban_next-step for the card before any edit.",
      "Call context_pack with include_precheck true and read agent-context and the matched playbook resource.",
      "Verify the card and active cardtask are both in doing.",
    ],
  },
  {
    name: "ukar-groom",
    title: "UKAR Groom Card",
    description: "Prepare a card under card policy v2 with scope doc, ontology links, criteria, and decomposition.",
    playbookType: "feature",
    requireCard: true,
    steps: [
      "Write or inspect the v2 scope doc in 12-Scope-Docs with Problem, Value, Operation, Boundaries, and Deliveries.",
      "Ensure ASD-STE100 English, 2-6 criteria, and ontology links.",
      "Run kanban_grooming-validate and cardtask_decompose.",
    ],
  },
  {
    name: "ukar-bugfix",
    title: "UKAR Bug Fix",
    description: "Execute a repro-before-fix workflow with measured real-surface verification.",
    playbookType: "bug-fix",
    requireCard: true,
    steps: [
      "Check episodic_precheck and reproduce the bug with a failing test or trace before patching.",
      "Record failed hypotheses via context_failed-attempt-record with exact technical tokens first.",
      "Apply the smallest root-cause fix, confirm on the real surface, and record measured evidence.",
    ],
  },
  {
    name: "ukar-feature",
    title: "UKAR Feature",
    description: "Build a scoped hexagonal vertical slice backed by ontology links and measured proof.",
    playbookType: "feature",
    requireCard: true,
    steps: [
      "Search existing code with domainmap_rag-search before creating files.",
      "Implement a clean vertical slice respecting domain, app, and infra layers.",
      "Run targeted tests with -race, archtest, and real-surface verification.",
    ],
  },
  {
    name: "ukar-refactor",
    title: "UKAR Refactor",
    description: "Refactor safely using characterization tests and subtract-before-add discipline.",
    playbookType: "refactoring",
    requireCard: true,
    steps: [
      "Verify existing tests pass before editing structure.",
      "Remove dead complexity before adding abstractions.",
      "Re-run tests, archtest, and build with zero regressions.",
    ],
  },
  {
    name: "ukar-review-gate",
    title: "UKAR Review Gate",
    description: "Verify playbook dispositions, principle citations, premise checks, and cross-vendor antagonist clearance.",
    playbookType: "security",
    requireCard: true,
    steps: [
      "Confirm every required playbook step is done or skipped with an explicit reason.",
      "Triage quarantined worker claims with episodic_quarantine-review and confirm measured real-surface proof.",
      "Run cross-vendor antagonist challenge and verify artifact hash matches before moving to tested.",
    ],
  },
  {
    name: "ukar-handoff",
    title: "UKAR Session Handoff",
    description: "Summarize session state, publish KB drafts, and generate a clean handoff.",
    playbookType: "investigation",
    requireCard: false,
    steps: [
      "Record durable findings with workspace_kb-add and workspace_kb-publish.",
      "Call handoff_generate with exact test outcomes and remaining items.",
      "Finish the session via context_session-finish so episodic memory consolidates.",
      "Label every claim as measured, inferred, or guess.",
    ],
  },
  {
    name: "ukar-frame",
    title: "UKAR Frame Problem",
    description: "Sharpen problem intent, domain vocabulary, and non-goals before creating or grooming a Kanban card.",
    playbookType: "feature",
    requireCard: false,
    steps: [
      "Restate the user intent, domain vocabulary, and non-goals before creating a Kanban card.",
      "Search existing code and decisions with workspace_kb-search, ontology_brief, and domainmap_rag-search.",
      "Identify affected bounded contexts, invariants, and whether a Spock spec is required.",
      "Convert the framed scope into a card via kanban_card-create and follow ukar-groom.",
    ],
  },
  {
    name: "ukar-unslop",
    title: "UKAR Pre-Review Unslop",
    description: "Clean the diff, check file size and boundary limits, and confirm measured proof before moving a card to review.",
    playbookType: "refactoring",
    requireCard: true,
    steps: [
      "Inspect the full diff and remove dead code, redundant comments, and speculative fallbacks.",
      "Verify every touched Go file is at most 540 lines and respects hexagonal boundaries via archtest.",
      "Confirm every claim carries measured test or build proof and mark criteria with kanban_card-criteria-meet.",
      "Move the card to review only after clean tests and follow ukar-review-gate.",
    ],
  },
];

async function fetchNextStepSummary(
  client: CoreClient,
  cardId: string,
  workspaceId?: string,
): Promise<string | null> {
  if (!cardId || typeof client?.callTool !== "function") {
    return null;
  }
  try {
    const args: Record<string, unknown> = { card_id: cardId };
    if (workspaceId) args.workspace_id = workspaceId;
    const res = await client.callTool("kanban.next-step", args);
    if (!res || typeof res !== "object") return null;
    const r = res as Record<string, unknown>;
    if ("isError" in r && r.isError) return null;
    const intent = typeof r.Intent === "string" ? r.Intent : typeof r.intent === "string" ? r.intent : "";
    const wt = typeof r.work_type === "string" ? r.work_type : "";
    const blocked = r.Blocked === true || r.blocked === true;
    if (!intent && !wt) return null;
    return `Live next-step: intent=${intent || "unknown"} work_type=${wt || "unspecified"} blocked=${blocked}.`;
  } catch {
    return null;
  }
}

export function registerSdlcPrompts(server: McpServer, client: CoreClient): void {
  if (typeof server.registerPrompt !== "function") {
    return;
  }
  for (const spec of PROMPT_SPECS) {
    server.registerPrompt(
      spec.name,
      {
        title: spec.title,
        description: spec.description,
        argsSchema: {
          card_id: spec.requireCard
            ? z.string().describe("Target kanban card ID (e.g. CD-SWARM-04)")
            : z.string().optional().describe("Optional active kanban card ID"),
          workspace_id: z.string().optional().describe("Target workspace ID"),
        },
      },
      async (args): Promise<GetPromptResult> => {
        const cardId = (args.card_id ?? "").trim();
        const ws = (args.workspace_id ?? "").trim() || "<workspace_id>";
        const lines: string[] = [
          `Stage prompt: ${spec.name}`,
          `Workspace: ${ws}`,
        ];
        if (cardId) {
          lines.push(`Card: ${cardId}`);
          lines.push(`Agent context URI: ukar://${ws}/agent-context/card/${cardId}`);
        }
        lines.push(`Playbook URI: ukar://playbooks/${spec.playbookType}`);
        const live = cardId ? await fetchNextStepSummary(client, cardId, args.workspace_id) : null;
        if (live) lines.push(live);
        lines.push("Steps:");
        spec.steps.forEach((step, idx) => lines.push(`${idx + 1}. ${step}`));
        lines.push("Rules: Use ASD-STE100 English. Label evidence as measured, inferred, or guess.");
        return {
          description: spec.description,
          messages: [
            {
              role: "user",
              content: { type: "text", text: lines.join("\n") },
            },
          ],
        };
      },
    );
  }
}
