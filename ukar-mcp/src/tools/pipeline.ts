/**
 * Pipeline MCP tool definitions — forwards POST /tools/pipeline.* to ukar-core.
 *
 * Tools (6):
 *   pipeline.activate     — Start a new pipeline run
 *   pipeline.cancel       — Cancel a running pipeline
 *   pipeline.query        — Query the latest run status for a pipeline
 *   pipeline.retry        — Retry a failed pipeline run
 *   pipeline.init         — Initialise a new pipeline definition
 *   pipeline.version-bump — Bump the version field of a pipeline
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

/** Number of tools registered by registerPipelineTools. */
export const PIPELINE_TOOL_COUNT = 6;

/** Registers all pipeline.* tools on `server`. */
export function registerPipelineTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "pipeline.activate",
    {
      description: "Start a new pipeline run for the given pipeline on a specific branch.",
      inputSchema: {
        pipeline_id: z.string().min(1).describe("Pipeline identifier"),
        branch: z.string().optional().describe("Branch to run the pipeline on (default: main)"),
      },
    },
    fwd("pipeline.activate"),
  );

  server.registerTool(
    "pipeline.cancel",
    {
      description: "Cancel a running pipeline. Accepts pipeline_id (preferred) or run_id for backward compat.",
      inputSchema: {
        pipeline_id: z.string().optional().describe("Pipeline identifier (preferred)"),
        run_id: z.string().optional().describe("Run identifier (legacy, use pipeline_id instead)"),
      },
    },
    fwd("pipeline.cancel"),
  );

  server.registerTool(
    "pipeline.query",
    {
      description: "Query the latest run status for a pipeline. Returns {pipeline, templates} — templates lists available stacks.",
      inputSchema: {
        pipeline_id: z.string().min(1).describe("Pipeline identifier to query"),
      },
    },
    fwd("pipeline.query"),
  );

  server.registerTool(
    "pipeline.retry",
    {
      description: "Retry a failed or cancelled pipeline. Accepts pipeline_id (preferred) or run_id for backward compat.",
      inputSchema: {
        pipeline_id: z.string().optional().describe("Pipeline identifier (preferred)"),
        run_id: z.string().optional().describe("Run identifier (legacy, use pipeline_id instead)"),
      },
    },
    fwd("pipeline.retry"),
  );

  server.registerTool(
    "pipeline.init",
    {
      description: "Initialise a new pipeline definition. Returns {pipeline, scaffold_files} with stack-specific starter files.",
      inputSchema: {
        name: z.string().min(1).describe("Pipeline name"),
        project_id: z.string().min(1).describe("Project identifier"),
        stack: z.enum(["typescript-app", "typescript-lib", "python", "swift", "kotlin"]).optional().describe("Project stack (default: typescript-app)"),
      },
    },
    fwd("pipeline.init"),
  );

  server.registerTool(
    "pipeline.version-bump",
    {
      description: "Bump the version of a pipeline. When workspace_dir provided, writes version to stack-appropriate file (package.json, pyproject.toml, build.gradle.kts).",
      inputSchema: {
        pipeline_id: z.string().min(1).describe("Pipeline identifier"),
        new_version: z.string().min(1).describe("New version string (e.g. 1.2.3)"),
        workspace_dir: z.string().optional().describe("Workspace directory to write version file into"),
        stack: z.enum(["typescript-app", "typescript-lib", "python", "kotlin"]).optional().describe("Stack determines which file is updated (default: typescript-app)"),
      },
    },
    fwd("pipeline.version-bump"),
  );
}
