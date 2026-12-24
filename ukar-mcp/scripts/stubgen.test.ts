import { describe, expect, it } from "vitest";
import { renderObject, sanitizeFile, stubSource, tsType, type JsonSchema } from "./stubgen.js";

describe("tsType — scalars and composites", () => {
  it("maps primitives", () => {
    expect(tsType({ type: "string" }, "")).toBe("string");
    expect(tsType({ type: "integer" }, "")).toBe("number");
    expect(tsType({ type: "number" }, "")).toBe("number");
    expect(tsType({ type: "boolean" }, "")).toBe("boolean");
  });

  it("renders enums as string-literal unions", () => {
    expect(tsType({ type: "string", enum: ["high", "medium", "low"] }, "")).toBe(
      '"high" | "medium" | "low"',
    );
  });

  it("renders arrays with item type", () => {
    expect(tsType({ type: "array", items: { type: "string" } }, "")).toBe("string[]");
  });

  it("renders the type-as-array nullable form as a union (regression)", () => {
    expect(tsType({ type: ["string", "null"] }, "")).toBe("string | null");
    expect(tsType({ type: ["integer", "null"] }, "")).toBe("number | null");
  });

  it("renders anyOf as a deduplicated union", () => {
    expect(tsType({ anyOf: [{ type: "string" }, { type: "number" }, { type: "string" }] }, "")).toBe(
      "string | number",
    );
  });

  it("renders record for open objects", () => {
    expect(tsType({ type: "object", additionalProperties: { type: "string" } }, "")).toBe(
      "Record<string, string>",
    );
    expect(tsType({ type: "object" }, "")).toBe("Record<string, unknown>");
  });
});

describe("renderObject — required vs optional, nesting", () => {
  it("marks optional fields with ? and keeps required bare", () => {
    const schema: JsonSchema = {
      type: "object",
      properties: { id: { type: "string" }, note: { type: "string" } },
      required: ["id"],
    };
    const out = renderObject(schema, "");
    expect(out).toContain("id: string;");
    expect(out).toContain("note?: string;");
  });

  it("renders an empty object as {} (no-arg tool)", () => {
    expect(renderObject({ type: "object" }, "")).toBe("{\n}");
  });

  it("renders nested objects inline", () => {
    const schema: JsonSchema = {
      type: "object",
      properties: { meta: { type: "object", properties: { k: { type: "string" } }, required: ["k"] } },
      required: ["meta"],
    };
    const out = renderObject(schema, "");
    expect(out).toContain("meta: {");
    expect(out).toContain("k: string;");
  });
});

describe("sanitizeFile", () => {
  it("replaces dots and dashes with underscore", () => {
    expect(sanitizeFile("kanban.card-create")).toBe("kanban_card_create");
    expect(sanitizeFile("sidetask-create")).toBe("sidetask_create");
  });
});

describe("stubSource", () => {
  it("no-arg tool yields a Record<string, never> alias (not an empty interface)", () => {
    const src = stubSource("ukar-kanban", "kanban.board-stats", "Board stats.", { type: "object" });
    expect(src).toContain('export const toolName = "kanban.board-stats" as const;');
    expect(src).toContain("export type Input = Record<string, never>;");
    expect(src).not.toContain("export interface Input");
    expect(src).toContain("export type Output = unknown;");
    expect(src).toContain("export type Fn = (input: Input) => Promise<Output>;");
  });

  it("tool with props yields an Input interface", () => {
    const src = stubSource("ukar-kanban", "kanban.card-create", "Create.", {
      type: "object",
      properties: { id: { type: "string" } },
      required: ["id"],
    });
    expect(src).toContain("export interface Input {");
    expect(src).toContain("id: string;");
  });
});
