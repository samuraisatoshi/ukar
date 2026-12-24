/**
 * Oracle agent-digest MCP tool definitions (CD-ORACLE-DIGEST-GENERATOR) —
 * forwards to ukar-core's oracle.digest-generate endpoint. Separate module
 * from rag_oracle_guidefactory.ts because this is a distinct pipeline
 * (compress an EXISTING guide section via a local LLM, dry-run only) rather
 * than drafting a brand-new guide from source code.
 *
 * Tools (2):
 *   oracle.digest-generate — compress one guide section into a single dense
 *     paragraph for agent-facing retrieval (oracle_consult/rag_oracle-search).
 *     Dry-run: returns the digest text, writes nothing to disk.
 *   oracle.digest-backfill — run the above over every non-example section of
 *     each listed guide and write a companion "<slug>-digest.md" file,
 *     sequentially, aggregating per-guide success/error (never aborts the
 *     whole batch on one failure -- same resilience as
 *     oracle.guide-factory-batch).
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

/** Number of tools registered by registerOracleDigestTools. */
export const RAG_ORACLE_DIGEST_TOOL_COUNT = 2;

/** Registers the oracle.digest-generate and oracle.digest-backfill tools on `server`. */
export function registerOracleDigestTools(
  server: McpServer,
  client: CoreClient,
): void {
  server.registerTool(
    "oracle.digest-generate",
    {
      description:
        "Reads one H2 section of a real Oracle guide (docs/oracle-guides/<guide_slug>.md). It compresses the section, via a local LLM, into a single dense paragraph aimed at agent-facing retrieval (oracle_consult/rag_oracle-search). It never invents facts, parameters or error codes that are not already in the source text. Dry-run only: returns {digest, guide_slug, section_slug}, writes nothing to disk. Returns an error (HTTP 404) when the guide or section doesn't exist.",
      inputSchema: z.object({
        guide_slug: z.string().describe("Oracle guide slug, e.g. \"antagonist-gate\" (docs/oracle-guides/antagonist-gate.md)."),
        section_slug: z.string().describe("H2 section slug within the guide, e.g. \"antagonist-gate-outcomes\"."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.digest-generate", (input ?? {}) as Record<string, unknown>)),
  );

  server.registerTool(
    "oracle.digest-backfill",
    {
      description:
        "Runs oracle.digest-generate over every non-example H2 section of each listed guide. It writes a companion docs/oracle-guides/<slug>-digest.md file. The file copies the frontmatter domain/related_tools/tags verbatim from the source guide. The file has one '## <section>-digest' for each digested section. Processes guides SEQUENTIALLY, never concurrently, aggregating per-guide success/error instead of aborting the whole batch on the first failure -- same resilience pattern as oracle.guide-factory-batch. Does NOT run oracle.reindex -- that is a deliberate separate follow-up call. Returns {processed, results: [{guide_slug, digest_guide_path, sections_processed}], errors: [{guide_slug, error}]}.",
      inputSchema: z.object({
        guide_slugs: z.array(z.string()).min(1).describe("Oracle guide slugs to backfill, e.g. [\"antagonist-gate\", \"skillforge-candidates\"]."),
      }),
    },
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool("oracle.digest-backfill", (input ?? {}) as Record<string, unknown>)),
  );
}
