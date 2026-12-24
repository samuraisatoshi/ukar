/**
 * Azure DevOps PR management MCP tools.
 *
 * Tools (5):
 *   ado.pr-create   — Create a Pull Request in Azure Repos
 *   ado.pr-list     — List or get Pull Requests
 *   ado.pr-abandon  — Abandon (close) a Pull Request
 *   ado.pr-merge    — Complete (merge) a Pull Request
 *   ado.pr-approve  — Set reviewer vote on a Pull Request
 *
 * Auth: PAT is read from the OS Keychain by ukar-core (KeyringStore).
 * Raw credentials are never accepted as MCP input or returned in output.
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

/** Number of tools registered by registerADOSyncTools. */
export const ADOSYNC_TOOL_COUNT = 12;

const ORG_DESC = "Azure DevOps organisation name (default: UKAR_ADO_ORG config)";
const PROJECT_DESC = "Azure DevOps project name (e.g. 'IA')";
const REPO_DESC = "Repository name (e.g. 'ukar')";
const PR_ID_DESC = "Pull Request ID";

/** Registers Azure DevOps PR management tools on `server`. */
export function registerADOSyncTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  // ── ado.pr-create ──────────────────────────────────────────────────────────

  server.registerTool(
    "ado.pr-create",
    {
      description:
        "Create a Pull Request in Azure Repos. " +
        "Auth uses PAT from OS Keychain — never pass credentials as input. " +
        "Returns PR id, URL, and status.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        repository: z.string().describe(REPO_DESC),
        title: z.string().describe("Pull Request title"),
        description: z.string().optional().describe("Pull Request description"),
        source_branch: z.string().describe("Source branch name (e.g. 'dev')"),
        target_branch: z.string().describe("Target branch name (e.g. 'staging')"),
        work_item_ids: z.array(z.number().int()).optional().describe("Azure work item IDs to link"),
        reviewers: z.array(z.string()).optional().describe("Reviewer email addresses"),
      },
    },
    fwd("ado.pr-create"),
  );

  // ── ado.pr-list ────────────────────────────────────────────────────────────

  server.registerTool(
    "ado.pr-list",
    {
      description:
        "List Pull Requests in a repository, or get a single PR by ID. " +
        "Filters by status: active (default) | abandoned | completed | all.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        repository: z.string().describe(REPO_DESC),
        status: z.enum(["active", "abandoned", "completed", "all"]).optional().describe("PR status filter (default: active)"),
        pull_request_id: z.number().int().optional().describe("Fetch a single PR by ID"),
        top: z.number().int().min(1).max(100).optional().describe("Maximum results (default: 25)"),
      },
    },
    fwd("ado.pr-list"),
  );

  // ── ado.pr-abandon ─────────────────────────────────────────────────────────

  server.registerTool(
    "ado.pr-abandon",
    {
      description: "Abandon (close without merging) a Pull Request. This action is reversible — an abandoned PR can be reactivated.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        repository: z.string().describe(REPO_DESC),
        pull_request_id: z.number().int().describe(PR_ID_DESC),
      },
    },
    fwd("ado.pr-abandon"),
  );

  // ── ado.pr-merge ───────────────────────────────────────────────────────────

  server.registerTool(
    "ado.pr-merge",
    {
      description:
        "Complete (merge) a Pull Request. " +
        "merge_strategy: squash (default) | rebase | rebaseMerge | noFastForward.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        repository: z.string().describe(REPO_DESC),
        pull_request_id: z.number().int().describe(PR_ID_DESC),
        merge_strategy: z.enum(["squash", "rebase", "rebaseMerge", "noFastForward"]).optional().describe("Merge strategy (default: squash)"),
        commit_message: z.string().optional().describe("Optional merge commit message"),
        delete_source_branch: z.boolean().optional().describe("Delete source branch after merge (default: false)"),
      },
    },
    fwd("ado.pr-merge"),
  );

  // ── ado.pr-approve ─────────────────────────────────────────────────────────

  server.registerTool(
    "ado.pr-approve",
    {
      description:
        "Set a reviewer vote on a Pull Request. " +
        "vote: 10=Approved, 5=Approved with suggestions, 0=No vote, -5=Waiting for author, -10=Rejected.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        repository: z.string().describe(REPO_DESC),
        pull_request_id: z.number().int().describe(PR_ID_DESC),
        reviewer_email: z.string().describe("Reviewer email address (e.g. user@domain.com)"),
        vote: z.union([
          z.literal(10),
          z.literal(5),
          z.literal(0),
          z.literal(-5),
          z.literal(-10),
        ]).describe("Vote value: 10=Approved, 5=Approved w/ suggestions, 0=No vote, -5=Waiting, -10=Rejected"),
      },
    },
    fwd("ado.pr-approve"),
  );

  // ── ado.comments-list ──────────────────────────────────────────────────────

  server.registerTool(
    "ado.comments-list",
    {
      description:
        "List comments on an Azure DevOps work item. " +
        "Returns id, author, timestamp, and plain-text body (HTML stripped). " +
        "Use since_id to fetch only comments newer than a known ID.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        work_item_id: z.number().int().describe("Work item ID (e.g. 42)"),
        since_id: z.number().int().optional().describe("Return only comments with id > since_id"),
      },
    },
    fwd("ado.comments-list"),
  );

  // ── ado.comments-reply ────────────────────────────────────────────────────

  server.registerTool(
    "ado.comments-reply",
    {
      description:
        "Post a new comment on an Azure DevOps work item. " +
        "Auth uses PAT from OS Keychain — never pass credentials as input.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        work_item_id: z.number().int().describe("Work item ID to comment on"),
        text: z.string().describe("Comment body (plain text or HTML)"),
      },
    },
    fwd("ado.comments-reply"),
  );

  // ── ado.board-setup ───────────────────────────────────────────────────────

  server.registerTool(
    "ado.board-setup",
    {
      description:
        "Configure an Azure DevOps board with the UKAR kanban pipeline columns. " +
        "Default layout (8 columns): Backlog → Grooming → Ready → Doing → Review → Blocked → Tested → Done. " +
        "Set include_formal_spec=true to insert a 'Formal Spec' column after Grooming. " +
        "Set dry_run=true to preview the change without applying it.",
      inputSchema: {
        project: z.string().describe(PROJECT_DESC),
        team: z.string().describe("Azure DevOps team name (e.g. 'IA Team')"),
        include_formal_spec: z.boolean().optional().describe("Insert Formal Spec column after Grooming (default: false)"),
        dry_run: z.boolean().optional().describe("Preview columns without applying (default: false)"),
      },
    },
    fwd("ado.board-setup"),
  );

  // ── ado.pipelines-generate ────────────────────────────────────────────────

  server.registerTool(
    "ado.pipelines-generate",
    {
      description:
        "Generate Azure DevOps pipeline YAML files for a workspace. " +
        "Writes azure-pipelines-branch.yml (CI, triggers on feature/*) and " +
        "azure-pipelines.yml (CD, triggers on main/master) to workspace_dir. " +
        "Returns file paths and Variable Group setup instructions.",
      inputSchema: {
        workspace_dir: z.string().describe("Absolute path to the workspace directory where YAML files are written"),
        workspace_name: z.string().optional().describe("Workspace name used in Variable Group name (defaults to directory basename)"),
        stack: z.string().optional().describe("Dagger stack name (e.g. 'go', 'typescript-plugin', 'python'; default: 'go')"),
        deploy_target: z.string().optional().describe("Deploy target for Variable Group instructions (e.g. 'gcp-cloud-run', 'aws-ecs', 'azure-container-apps')"),
        card_id: z.string().optional().describe("Kanban card ID to embed in the release pipeline for traceability (e.g. 'CD-042')"),
      },
    },
    fwd("ado.pipelines-generate"),
  );

  // ── ado.test-plan-create ──────────────────────────────────────────────────

  server.registerTool(
    "ado.test-plan-create",
    {
      description:
        "Create a new Azure DevOps Test Plan for a sprint. " +
        "Returns plan_id, suite_id, and URL. " +
        "Use plan_id + suite_id with ado.test-suite-sync to populate test cases.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        sprint_name: z.string().describe("Sprint name (e.g. 'Sprint 1' or 'SP-033')"),
        area_path: z.string().optional().describe("Area path (e.g. 'MyProject\\\\AgenticCoding')"),
        iteration: z.string().optional().describe("Iteration path (e.g. 'MyProject\\\\Sprint 1')"),
      },
    },
    fwd("ado.test-plan-create"),
  );

  // ── ado.test-suite-sync ───────────────────────────────────────────────────

  server.registerTool(
    "ado.test-suite-sync",
    {
      description:
        "Scan a directory for test functions and create Test Cases in an Azure DevOps Test Suite. " +
        "Supports TypeScript (it/test), Python (def test_), C# ([Test]/[Fact]), Go (func Test*), and Java/Kotlin (@Test). " +
        "Already-existing test cases are skipped (idempotent). " +
        "Run ado.test-plan-create first to get plan_id and suite_id.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        plan_id: z.number().int().describe("Test Plan ID (from ado.test-plan-create)"),
        suite_id: z.number().int().describe("Test Suite ID (from ado.test-plan-create)"),
        test_dir: z.string().describe("Absolute path to the directory containing test files"),
        stack: z.string().optional().describe("Stack hint: 'typescript', 'python', 'csharp', 'java', 'go' (auto-detect if omitted)"),
      },
    },
    fwd("ado.test-suite-sync"),
  );

  // ── ado.test-run-link ─────────────────────────────────────────────────────

  server.registerTool(
    "ado.test-run-link",
    {
      description:
        "Link Azure Pipelines CI test results to Test Cases in a Test Suite. " +
        "Fetches run results for build_id, matches them to existing Test Cases by title, " +
        "and updates outcomes (Passed/Failed/Blocked/NotExecuted). " +
        "Run ado.test-suite-sync first to ensure Test Cases exist.",
      inputSchema: {
        org: z.string().optional().describe(ORG_DESC),
        project: z.string().describe(PROJECT_DESC),
        build_id: z.number().int().describe("Azure Pipelines build/run ID"),
        plan_id: z.number().int().describe("Test Plan ID"),
        suite_id: z.number().int().describe("Test Suite ID"),
      },
    },
    fwd("ado.test-run-link"),
  );
}
