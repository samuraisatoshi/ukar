/**
 * ADO Ops MCP tool definitions (EP-042 W3 / CD-335).
 *
 * Tools (15):
 *   Board (3):
 *     azure-board-setup        — configure board columns + state mappings
 *     azure-board-column-list  — list board columns for a project/team
 *     azure-board-field-map    — get card-colour / swimlane field mappings
 *
 *   Test Plans (5):
 *     azure-testplan-create  — create a test plan in a project
 *     azure-testplan-list    — list test plans in a project
 *     azure-testrun-create   — create a test run under a plan
 *     azure-testrun-update   — update test run state
 *     azure-testcase-list    — list test cases within a plan/suite
 *
 *   Pipelines (7):
 *     azure-pipeline-trigger  — trigger a pipeline run
 *     azure-pipeline-get      — get full details of a run
 *     azure-pipeline-list     — list pipeline definitions in a project
 *     azure-pipeline-history  — list recent runs for a pipeline
 *     azure-pipeline-cancel   — cancel a running pipeline
 *     azure-pipeline-retry    — trigger a new run (retry) on a pipeline
 *     azure-pipeline-status   — slim status snapshot for polling
 *
 * PAT credentials are resolved server-side from the credential store.
 * SA keys / credentials must never be passed as tool arguments (OWASP A02).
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

/** Number of tools registered by registerADOOpsTools. */
export const ADOOPS_TOOL_COUNT = 15;

const TEST_RUN_STATES = ["notStarted", "inProgress", "completed", "aborted"] as const;

/** Registers all 15 ADO Ops tools on `server`. */
export function registerADOOpsTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  // ── Board ────────────────────────────────────────────────────────────────────

  server.registerTool(
    "azure-board-setup",
    {
      description:
        "Configure board columns and state mappings for an Azure DevOps team board. " +
        "Replaces existing column definitions with the provided list.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        team_id:    z.string().describe("Team ID or name (e.g. 'MyProject Team')"),
        board_id:   z.string().describe("Board ID or name (e.g. 'Stories')"),
        columns: z.array(z.object({
          name:           z.string().describe("Column display name"),
          column_type:    z.enum(["incoming", "inProgress", "outgoing"]).optional().describe("Column type"),
          is_split:       z.boolean().optional().describe("Whether to split into Doing/Done sub-columns"),
          item_limit:     z.number().int().optional().describe("WIP item limit (0 = unlimited)"),
          state_mappings: z.record(z.string(), z.string()).optional().describe("workItemType → state name"),
        })).describe("Ordered list of columns to set"),
      },
    },
    fwd("azure-board-setup"),
  );

  server.registerTool(
    "azure-board-column-list",
    {
      description: "List the current columns for an Azure DevOps team board.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        team_id:    z.string().describe("Team ID or name"),
        board_id:   z.string().describe("Board ID or name (e.g. 'Stories')"),
      },
    },
    fwd("azure-board-column-list"),
  );

  server.registerTool(
    "azure-board-field-map",
    {
      description: "Get card-colour and swimlane field mapping rules for a board.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        team_id:    z.string().describe("Team ID or name"),
        board_id:   z.string().describe("Board ID or name"),
      },
    },
    fwd("azure-board-field-map"),
  );

  // ── Test Plans ────────────────────────────────────────────────────────────────

  server.registerTool(
    "azure-testplan-create",
    {
      description: "Create a new test plan in an Azure DevOps project.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        name:       z.string().describe("Test plan display name"),
      },
    },
    fwd("azure-testplan-create"),
  );

  server.registerTool(
    "azure-testplan-list",
    {
      description: "List all test plans in an Azure DevOps project.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
      },
    },
    fwd("azure-testplan-list"),
  );

  server.registerTool(
    "azure-testrun-create",
    {
      description: "Create a new test run under an existing test plan.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        plan_id:    z.number().int().describe("Test plan ID"),
        name:       z.string().describe("Test run display name"),
      },
    },
    fwd("azure-testrun-create"),
  );

  server.registerTool(
    "azure-testrun-update",
    {
      description: "Update the state of an existing test run.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        run_id:     z.number().int().describe("Test run ID"),
        state:      z.enum(TEST_RUN_STATES).describe("New run state"),
      },
    },
    fwd("azure-testrun-update"),
  );

  server.registerTool(
    "azure-testcase-list",
    {
      description: "List test cases within a test plan/suite.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        plan_id:    z.number().int().describe("Test plan ID"),
        suite_id:   z.number().int().describe("Test suite ID (root suite ID == plan ID)"),
      },
    },
    fwd("azure-testcase-list"),
  );

  // ── Pipelines ─────────────────────────────────────────────────────────────────

  server.registerTool(
    "azure-pipeline-trigger",
    {
      description:
        "Trigger a new run of an Azure DevOps pipeline. " +
        "Optionally specify a branch and template variables.",
      inputSchema: {
        project_id:  z.string().describe("ADO project ID or name"),
        pipeline_id: z.number().int().describe("Pipeline definition ID"),
        branch:      z.string().optional().describe("Source branch (default: pipeline default branch)"),
        params:      z.record(z.string(), z.string()).optional().describe("Template variable overrides (key → value)"),
      },
    },
    fwd("azure-pipeline-trigger"),
  );

  server.registerTool(
    "azure-pipeline-get",
    {
      description: "Get full details of a specific pipeline run including URL and timing.",
      inputSchema: {
        project_id:  z.string().describe("ADO project ID or name"),
        pipeline_id: z.number().int().describe("Pipeline definition ID"),
        run_id:      z.number().int().describe("Pipeline run ID"),
      },
    },
    fwd("azure-pipeline-get"),
  );

  server.registerTool(
    "azure-pipeline-list",
    {
      description: "List all pipeline definitions in an Azure DevOps project.",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
      },
    },
    fwd("azure-pipeline-list"),
  );

  server.registerTool(
    "azure-pipeline-history",
    {
      description:
        "List recent runs for a pipeline, newest first. " +
        "Use `top` to limit results (default: 20) and `branch` to filter by branch.",
      inputSchema: {
        project_id:  z.string().describe("ADO project ID or name"),
        pipeline_id: z.number().int().describe("Pipeline definition ID"),
        top:         z.number().int().optional().describe("Max results to return (default: 20)"),
        branch:      z.string().optional().describe("Filter runs by source branch"),
      },
    },
    fwd("azure-pipeline-history"),
  );

  server.registerTool(
    "azure-pipeline-cancel",
    {
      description:
        "Request cancellation of an in-progress pipeline run. " +
        "Uses the Build API (run_id maps 1:1 to build ID in ADO).",
      inputSchema: {
        project_id: z.string().describe("ADO project ID or name"),
        run_id:     z.number().int().describe("Pipeline run ID (= ADO build ID)"),
      },
    },
    fwd("azure-pipeline-cancel"),
  );

  server.registerTool(
    "azure-pipeline-retry",
    {
      description:
        "Retry a pipeline by triggering a new run on the same pipeline and branch. " +
        "This creates a new run — it does not resume the failed run.",
      inputSchema: {
        project_id:  z.string().describe("ADO project ID or name"),
        pipeline_id: z.number().int().describe("Pipeline definition ID"),
        branch:      z.string().optional().describe("Branch to run on (default: pipeline default)"),
      },
    },
    fwd("azure-pipeline-retry"),
  );

  server.registerTool(
    "azure-pipeline-status",
    {
      description:
        "Get a slim status snapshot for a pipeline run: state, result, and timing only. " +
        "Optimised for polling — use azure-pipeline-get for full details.",
      inputSchema: {
        project_id:  z.string().describe("ADO project ID or name"),
        pipeline_id: z.number().int().describe("Pipeline definition ID"),
        run_id:      z.number().int().describe("Pipeline run ID"),
      },
    },
    fwd("azure-pipeline-status"),
  );
}
