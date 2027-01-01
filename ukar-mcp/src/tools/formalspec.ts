/**
 * FormalSpec MCP tool definitions — forwards POST /tools/formal-spec.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/vault/formalspec.go
 * (analyze/validate/report) and formalspec_tlc.go (tlc-run/tlc-status).
 * Zero business logic: each handler is a thin callTool forward.
 *
 * Tools (5):
 *   formal-spec.analyze     — Inspect a FormalSpec for structural completeness
 *   formal-spec.validate    — Validate that constraints reference defined properties
 *   formal-spec.report      — Generate a structured summary report of the FormalSpec
 *   formal-spec.tlc-run     — Run the tlc-rs model checker (no Java) on a
 *                             spec.tla/.cfg file pair, async (job_id)
 *   formal-spec.tlc-status  — Poll a formal-spec.tlc-run job by job_id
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

/** Number of tools registered by registerFormalSpecTools. */
export const FORMALSPEC_TOOL_COUNT = 9;

/** Common FormalSpec input fields shared across all three tools. */
const formalSpecSchema = {
  id: z.string().describe("Unique identifier for the formal specification"),
  title: z.string().min(1).describe("Human-readable title of the specification"),
  constraints: z
    .array(z.string())
    .optional()
    .describe("List of invariant constraints the system must satisfy"),
  properties: z
    .array(z.string())
    .optional()
    .describe("List of system properties referenced by constraints"),
  status: z
    .enum(["draft", "validated", "rejected"])
    .optional()
    .describe("Current lifecycle status of the specification"),
};

/** Registers all formal-spec.* tools on `server`. */
export function registerFormalSpecTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(name, { description, inputSchema }, fwd(name));
  };

  tool(
    "formal-spec.analyze",
    "Inspect a FormalSpec for structural completeness. Returns whether the spec has a title, constraints, and properties defined, along with any missing fields and suggestions. An id that starts with ---- is an inline TLA+ module. For it, the tool also runs the tlc-rs parse check (no model check). It answers 424 when tlc-rs 0.3.0 or later is missing.",
    formalSpecSchema,
  );

  tool(
    "formal-spec.validate",
    "Validate that every constraint in the FormalSpec references at least one defined property (case-insensitive substring match). Returns valid=true/false and a list of errors for any un-correlated constraints. An id that starts with ---- is an inline TLA+ module. For it, the tool runs only the tlc-rs parse check. It answers 424 when tlc-rs 0.3.0 or later is missing.",
    formalSpecSchema,
  );

  tool(
    "formal-spec.report",
    "Generate a structured summary report of the FormalSpec. Returns the spec id, title, status, a human-readable summary, and the full lists of constraints and properties.",
    formalSpecSchema,
  );

  tool(
    "formal-spec.tlc-run",
    "Run the tlc-rs model checker (a Rust port of TLC 2.19, no Java) on a spec.tla/.cfg file pair. Async — returns 202 {job_id, status:\"running\", engine} immediately; poll formal-spec.tlc-status for the result. Answers 424 with the install text when tlc-rs is missing or its version is not pinned (set UKAR_TLC_RS_BIN, or brew install samuraisatoshi/tap/tlc-rs). formal-spec.validate/analyze only parse an inline module and run no model check.",
    {
      spec_path: z
        .string()
        .describe("Path to the .tla spec file, relative to the repo root (or absolute within it)"),
      config_path: z
        .string()
        .optional()
        .describe("Path to the .cfg file, relative to the repo root (or absolute within it). Omit to use <Spec>.cfg from the folder of the spec."),
      timeout_seconds: z
        .number()
        .int()
        .positive()
        .optional()
        .describe("Max seconds to let tlc-rs run before it stops (default 600, capped at 1800)"),
    },
  );

  tool(
    "formal-spec.tlc-status",
    "Poll a formal-spec.tlc-run job by job_id. Returns {status: running|done|failed, valid, output, error, duration_ms} and, once the run ends, {result_class, engine}. result_class names the tlc-rs exit code (ok, invariant, temporal, deadlock, spec_error, limit, ...). A violation is status=failed with its class. valid=true needs exit code 0 and the line \"Model checking completed. No error has been found.\"",
    {
      job_id: z.string().describe("Job ID returned by formal-spec.tlc-run"),
    },
  );

  tool(
    "formal-spec.verify-scaffold",
    "Create a verification spec and Spock negative-mutation stub bound to git HEAD and SHA-256 hashes of covered files.",
    {
      id: z.string().min(1).describe("Verification spec identifier"),
      card_id: z.string().optional().describe("Parent kanban card ID"),
      title: z.string().min(1).describe("Short specification title"),
      engine: z.enum(["spock", "real-surface"]).optional().describe("Verification engine"),
      covered_files: z.array(z.string()).describe("Relative repository file paths covered by this spec"),
      invariants: z.array(z.string()).describe("Invariant names requiring negative mutation checks"),
      persist: z.boolean().optional().describe("Save the spec JSON to disk for drift checks"),
    },
  );

  tool(
    "formal-spec.verify-drift",
    "Check a stored verification spec or card for changed files, missing files, or uncaught negative mutations.",
    {
      workspace_id: z.string().optional().describe("Target workspace identifier"),
      spec_id: z.string().optional().describe("Single verification spec identifier to check"),
      card_id: z.string().optional().describe("Kanban card ID to check all linked specs"),
    },
  );

  tool(
    "formal-spec.proptest-scaffold",
    "Generate SpecTrace.tla, SpecTrace.cfg, an adapter contract, and a starter property test.",
    {
      workspace_id: z.string().optional().describe("Target workspace identifier"),
      id: z.string().min(1).describe("Verification spec identifier"),
      card_id: z.string().optional().describe("Parent kanban card ID"),
      title: z.string().optional().describe("Short title"),
      spec_module: z.string().min(1).describe("Base TLA+ module name"),
      language: z.enum(["go", "ts", "rust"]).optional().describe("Workspace test language (default go)"),
      actions: z.array(z.string()).optional().describe("Spec action names"),
      invariants: z.array(z.string()).optional().describe("Spec invariant names"),
      covered_files: z.array(z.string()).optional().describe("Relative source paths covered by conformance"),
      persist: z.boolean().optional().describe("Save initial tlc-conformance spec record"),
    },
  );

  tool(
    "formal-spec.conformance-verify",
    "Validate trace.jsonl against SpecTrace.tla with sandboxed tlc-rs. Checks a negative mutation, coverage, and spec weakening.",
    {
      workspace_id: z.string().optional().describe("Target workspace identifier"),
      spec_id: z.string().min(1).describe("Verification spec identifier"),
      card_id: z.string().optional().describe("Parent kanban card ID"),
      title: z.string().optional().describe("Short title"),
      spec_path: z.string().min(1).describe("Path to base .tla spec inside workspace root"),
      trace_spec_path: z.string().min(1).describe("Path to SpecTrace.tla inside workspace root"),
      trace_config_path: z.string().optional().describe("Optional path to SpecTrace.cfg inside workspace root"),
      trace_path: z.string().min(1).describe("Path to trace.jsonl inside workspace root"),
      coverage_path: z.string().optional().describe("Path to Go coverprofile or JSON coverage map inside workspace root"),
      coverage_pct_by_file: z.record(z.string(), z.number()).optional().describe("Optional coverage percentage map by relative file path"),
      covered_files: z.array(z.string()).optional().describe("Relative source paths that must have > 0% coverage"),
      invariants: z.array(z.string()).optional().describe("Declared invariant names"),
      prev_spec_tla: z.string().optional().describe("Optional previous TLA+ text for spec-weakening diff guard"),
      timeout_seconds: z.number().int().positive().optional().describe("Max seconds per tlc-rs run (default 60)"),
    },
  );
}
