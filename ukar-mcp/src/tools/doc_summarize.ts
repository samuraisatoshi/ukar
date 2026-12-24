// doc.summarize (model name doc_summarize): short triage summary of one file via POST /tools/doc.summarize.
// CD-DOC-SUMMARIZE-TOOL-D1: Oracle guide docs/oracle-guides/doc-summarize.md.

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

/** Number of tools registered by registerDocSummarizeTools. */
export const DOC_SUMMARIZE_TOOL_COUNT = 1;

export const DOC_SUMMARIZE_TYPES = ["overview", "sections", "fit"] as const;
export type DocSummarizeType = (typeof DOC_SUMMARIZE_TYPES)[number];

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) return { isError: true, content: r.content } as CallToolResult;
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

/** Registers doc.summarize on `server` (ukar-code profile). */
export function registerDocSummarizeTools(server: McpServer, client: CoreClient): void {
  server.registerTool(
    "doc.summarize",
    {
      description:
        "Give a short summary of one file, so that you can decide if you must read it. " +
        "Type overview returns 3 to 5 sentences and one line on when to read the file. " +
        "Type sections returns the headings or symbols of the file, with a ref for each range. " +
        "Type fit says yes, partial or no for your need, and it names the ranges to read. " +
        "Type fit needs the `need` input. " +
        "The answer is for triage only. " +
        "Read the source before you act on it. " +
        "The tool refuses a sensitive file.",
      inputSchema: {
        target: z.string().min(1).describe("A file path or a ref:file: ref of the file to summarize."),
        type: z.enum(DOC_SUMMARIZE_TYPES).describe("Kind of summary: overview, sections or fit."),
        need: z.string().optional().describe("What you look for in the file. Required for type fit."),
      },
    },
    async (input: { target: string; type: DocSummarizeType; need?: string }): Promise<CallToolResult> => {
      const body: Record<string, unknown> = { target: input.target, type: input.type };
      if (input.need !== undefined && input.need.trim() !== "") body.need = input.need;
      return toResult(await client.callTool("doc.summarize", body));
    },
  );
}
