// Tests of doc.summarize: registration, schema, forward, error pass-through and the STE lint of its texts.
// CD-DOC-SUMMARIZE-TOOL-D1.

import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { describe, expect, it, vi } from "vitest";
import { z } from "zod";
import type { CoreClient } from "../coreClient.js";
import { classify, normalizeToolName } from "../policy/classes.js";
import { lint } from "../ste/lint.js";
import { DOC_SUMMARIZE_TOOL_COUNT, registerDocSummarizeTools } from "./doc_summarize.js";

type Handler = (input: Record<string, unknown>) => Promise<CallToolResult>;

interface Config {
  description?: string;
  inputSchema?: Record<string, z.ZodType>;
}

interface Registered {
  name: string;
  config: Config;
  handler: Handler;
}

function setup(): { tools: Registered[]; callTool: ReturnType<typeof vi.fn> } {
  const callTool = vi.fn();
  const tools: Registered[] = [];
  const fake = {
    registerTool: (name: string, config: Config, handler: Handler) => {
      tools.push({ name, config, handler });
    },
  };
  registerDocSummarizeTools(fake as unknown as McpServer, { callTool } as unknown as CoreClient);
  return { tools, callTool };
}

function only(tools: Registered[]): Registered {
  const first = tools[0];
  if (first === undefined) throw new Error("doc.summarize was not registered");
  return first;
}

function schemaOf(tool: Registered): z.ZodObject<Record<string, z.ZodType>> {
  if (tool.config.inputSchema === undefined) throw new Error("doc.summarize has no input schema");
  return z.object(tool.config.inputSchema);
}

const OVERVIEW_ANSWER = {
  type: "overview",
  source_ref: "ref:file:docs/a.md",
  text: ["One.", "Two.", "Three."],
  when_to_read: "Read it to register a tool.",
  notice: "triage only: read the source before you act",
};

describe("doc.summarize registration", () => {
  it("registers one tool, doc.summarize, that the model sees as doc_summarize", () => {
    const { tools } = setup();
    expect(DOC_SUMMARIZE_TOOL_COUNT).toBe(1);
    expect(tools.map((t) => t.name)).toEqual(["doc.summarize"]);
    expect(normalizeToolName(only(tools).name)).toBe("doc_summarize");
  });

  it("runs in the 1500 token class of the budget", () => {
    expect(classify("doc.summarize")).toBe("other");
  });
});

describe("doc.summarize input schema", () => {
  const schema = schemaOf(only(setup().tools));

  it.each(["overview", "sections"])("accepts type %s with no need", (type) => {
    expect(schema.safeParse({ target: "docs/a.md", type }).success).toBe(true);
  });

  it("accepts type fit with a need", () => {
    expect(schema.safeParse({ target: "docs/a.md", type: "fit", need: "how to register a tool" }).success).toBe(true);
  });

  it("accepts a ref:file: ref as the target", () => {
    expect(schema.safeParse({ target: "ref:file:docs/a.md", type: "overview" }).success).toBe(true);
  });

  it("rejects a type that is not overview, sections or fit", () => {
    expect(schema.safeParse({ target: "docs/a.md", type: "summary" }).success).toBe(false);
  });

  it("rejects a missing or an empty target", () => {
    expect(schema.safeParse({ type: "overview" }).success).toBe(false);
    expect(schema.safeParse({ target: "", type: "overview" }).success).toBe(false);
  });

  it("does not take lang or model_role", () => {
    expect(Object.keys(schema.shape).sort()).toEqual(["need", "target", "type"]);
  });
});

describe("doc.summarize forward", () => {
  it("posts target, type and need to the doc.summarize route", async () => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue({ ...OVERVIEW_ANSWER, type: "fit", verdict: "yes" });

    const result = await only(tools).handler({ target: "docs/a.md", type: "fit", need: "how to register a tool" });

    expect(callTool).toHaveBeenCalledTimes(1);
    expect(callTool).toHaveBeenCalledWith("doc.summarize", { target: "docs/a.md", type: "fit", need: "how to register a tool" });
    expect(result.isError).toBeFalsy();
    expect(JSON.parse((result.content[0] as { text: string }).text)).toMatchObject({ type: "fit", verdict: "yes" });
  });

  it.each([[undefined], [""], ["   "]])("leaves need out of the body when need is %j", async (need) => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue(OVERVIEW_ANSWER);

    await only(tools).handler({ target: "docs/a.md", type: "overview", need });

    const body = callTool.mock.calls[0]?.[1] as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(["target", "type"]);
    expect(body).toEqual({ target: "docs/a.md", type: "overview" });
  });

  it("returns the core answer as JSON text for each type", async () => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue(OVERVIEW_ANSWER);

    const result = await only(tools).handler({ target: "ref:file:docs/a.md", type: "overview" });

    expect(callTool).toHaveBeenCalledWith("doc.summarize", { target: "ref:file:docs/a.md", type: "overview" });
    expect(JSON.parse((result.content[0] as { text: string }).text)).toEqual(OVERVIEW_ANSWER);
  });
});

describe("doc.summarize errors", () => {
  it.each([
    ["a refused file", "request error (HTTP 403): docsummary: the source is a sensitive file"],
    ["a missing file", "request error (HTTP 404): docsummary: the source was not found"],
    ["a model failure", "server error (HTTP 502): docsummary: the model call failed"],
  ])("returns %s as an error result, unchanged", async (_label, text) => {
    const { tools, callTool } = setup();
    callTool.mockResolvedValue({ isError: true, content: [{ type: "text", text }] });

    const result = await only(tools).handler({ target: ".env", type: "overview" });

    expect(result.isError).toBe(true);
    expect(result.content).toEqual([{ type: "text", text }]);
  });
});

describe("doc.summarize texts", () => {
  const { config } = only(setup().tools);
  const texts: [string, string][] = [
    ["description", config.description ?? ""],
    ...Object.entries(config.inputSchema ?? {}).map(([k, v]): [string, string] => [k, v.description ?? ""]),
  ];

  it.each(texts)("%s is not empty and follows the STE rule", (_where, text) => {
    expect(text).not.toBe("");
    const report = lint(text);
    const broken = report.violations.map((v) => `${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
    expect(broken).toEqual([]);
  });

  it("the description names the three types, the triage rule and the refusal", () => {
    const d = (config.description ?? "").toLowerCase();
    for (const word of ["overview", "sections", "fit", "yes, partial or no", "triage only", "read the source", "sensitive"]) {
      expect(d, word).toContain(word);
    }
  });
});
