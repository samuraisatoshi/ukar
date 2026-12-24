// Budget contract on hand-built legacy fixtures of the hot tools, edge cases and seeded fuzz:
// legacy → emulated lean shape → cap must stay within the class budget and 1,500 tokens.

import { describe, expect, it } from "vitest";
import { REF_HOW, capErrorText, capResult } from "./cap.js";
import { CLASS_BUDGETS, ERROR_TOKENS, TOTAL_TOKENS, classify, type ToolClass } from "./classes.js";
import { emulateLean, isErrorLike } from "./leanShapes.js";
import { tokensOf } from "./tokens.js";

type Obj = Record<string, unknown>;

/** Grows the string at obj[key] until the whole value has `target` tokens (±1). */
function padTo<T extends Obj>(obj: T, key: string, target: number): T {
  obj[key as keyof T] = "" as T[keyof T];
  const missing = target * 4 - JSON.stringify(obj).length;
  obj[key as keyof T] = "p".repeat(Math.max(0, missing)) as T[keyof T];
  return obj;
}

const line = (i: number) => `${i}: const value${i} = compute("${"x".repeat(Math.abs(i) % 40)}");`;
const criteria = (n: number) =>
  Array.from({ length: n }, (_, i) => ({ Description: `Criterion ${i}: ${"the system shall do the thing ".repeat(6)}`, Met: i % 2 === 0 }));

const FIXTURES: ReadonlyArray<{ tool: string; legacy: unknown; tokens?: number }> = [
  {
    tool: "file.search", tokens: 6971,
    legacy: padTo({
      path: "internal/app/kanban/service.go", total: 60,
      matches: Array.from({ length: 60 }, (_, i) => ({
        line: i * 7, match: line(i), context_before: [line(i - 1), line(i - 2)], context_after: [line(i + 1), line(i + 2)],
      })), pad: "",
    }, "pad", 6971),
  },
  {
    tool: "rag.oracle-search", tokens: 4784,
    legacy: padTo({
      results: Array.from({ length: 8 }, (_, i) => ({
        id: `guide-${i}#section`, guide: `guide-${i}`, title: `Section ${i}`, score: 0.81 - i / 100,
        content: Array.from({ length: 40 }, (_, j) => `Guide ${i} line ${j}: dense prose about the workflow.`).join("\n"),
      })), pad: "",
    }, "pad", 4784),
  },
  {
    tool: "cardtask.move", tokens: 333,
    legacy: padTo({
      id: "CD-X-T05", card_id: "CD-X", status: "doing", title: "Proxy policy", agent: "tm-1",
      allowed_tools_by_host: { claude: ["mcp__ukar-code__file_read"], opencode: ["ukar-code_file_read"] },
      contract: "", updated_at: "2026-11-29T14:00:00Z",
    }, "contract", 333),
  },
  {
    tool: "cardtask.validate",
    legacy: { id: "CD-X-T05", verdict: "validated", status: "validated", criteria: criteria(7), report: "r ".repeat(900) },
  },
  {
    tool: "file.edit-lines",
    legacy: { path: "/abs/src/a.ts", start_line: 10, end_line: 40, lines_delta: 6, diff_preview: Array.from({ length: 60 }, (_, i) => `+ ${line(i)}`).join("\n") },
  },
  {
    tool: "file.read",
    legacy: { path: "src/a.ts", total_lines: 600, returned_lines: 300, offset: 1, limit: 300, has_more: true, content: Array.from({ length: 300 }, (_, i) => line(i)).join("\n") },
  },
  {
    tool: "domainmap.rag-search",
    legacy: { workspace_id: "W", query: "q", results: Array.from({ length: 25 }, (_, i) => ({ entity_id: `pkg/x.Fn${i}`, workspace_id: "W", content: `func Fn${i} calls: ${"a.B, ".repeat(60)}`, score: 0.7 })) },
  },
  {
    tool: "kanban.card-get",
    legacy: { id: "CD-X", title: "T".repeat(200), status: "doing", priority: "high", epic_id: "EP", sprint_id: "SP", description: "d ".repeat(2500), criteria: criteria(13) },
  },
  {
    tool: "kanban.sprint-list",
    legacy: { sprints: Array.from({ length: 60 }, (_, i) => ({ id: `SP-${i}`, name: `Sprint ${i}`, status: "closed", goal: "g ".repeat(80), cards: ["a", "b"] })) },
  },
  { tool: "context.note-add", legacy: { id: "N-1", text: "lesson ".repeat(300), tags: ["a"], created_at: "2026-11-29" } },
  {
    tool: "cardtask.decompose",
    legacy: { card_id: "CD-X", count: 7, tasks: Array.from({ length: 7 }, (_, i) => ({ id: `CD-X-T0${i}`, title: `Task ${i}`, contract: "c ".repeat(200) })) },
  },
  { tool: "system.bash", legacy: { exit_code: 0, stdout: Array.from({ length: 2000 }, (_, i) => `out ${i}`).join("\n"), stderr: "" } },
  { tool: "file.read", legacy: { path: "min.js", total_lines: 1, content: "q".repeat(60000) } },
  { tool: "kanban.card-list", legacy: [] },
  { tool: "workspace.info", legacy: {} },
  { tool: "vault.read-section", legacy: "" },
  { tool: "cardtask.move", legacy: { ok: false, error: "gate blocked: ".repeat(400) } },
];

const R = "ref:test:0123456789abcdef0123456789abcdef";

/** Visible budget: errors 400; a mutation is cut only above the total; others their class budget. */
function budget(cls: ToolClass, value: unknown): number {
  if (isErrorLike(value)) return ERROR_TOKENS;
  return cls === "mutation" ? TOTAL_TOKENS : CLASS_BUDGETS[cls].tokens;
}

describe("budget fixtures (legacy → emulated core shape → cap)", () => {
  it("has at least 12 fixtures and the measured sizes", () => {
    expect(FIXTURES.length).toBeGreaterThanOrEqual(12);
    for (const f of FIXTURES) if (f.tokens) expect(Math.abs(tokensOf(f.legacy) - f.tokens), f.tool).toBeLessThanOrEqual(1);
  });

  for (const [i, f] of FIXTURES.entries()) {
    it(`#${i} ${f.tool} stays within its budget, or is raw and untouched`, () => {
      const cls = classify(f.tool);
      const lean = emulateLean(f.tool, f.legacy);
      if (cls === "mutation" && !isErrorLike(lean)) expect(tokensOf(lean)).toBeLessThanOrEqual(CLASS_BUDGETS.mutation.tokens);
      for (const input of [lean, f.legacy]) {
        const out = capResult(input, { cls, ref: R });
        if (cls === "raw") {
          expect(out.value).toBe(input);
          continue;
        }
        const t = tokensOf(out.value);
        expect(t, `${f.tool} ${t} tokens`).toBeLessThanOrEqual(budget(cls, input));
        if (out.truncated) expect(out.value).toMatchObject({ truncated: true, ref: R, how: expect.any(String) });
      }
    });
  }

  it("a cut list keeps the first rows; only a hot tool hint names the cursor", () => {
    const value = { items: Array.from({ length: 40 }, (_, i) => ({ id: i })) };
    const plain = capResult(value, { cls: "list", ref: R }).value as { items: unknown[]; how: string };
    expect(plain.items).toHaveLength(25);
    expect(plain.how).toBe(REF_HOW);
    const hot = capResult(value, { cls: "list", ref: R, hot: true }).value as { how: string };
    expect(hot.how).toBe(`${REF_HOW}, or cursor=25`);
  });

  it("the hot cursor equals the rows or whole lines left after every cut", () => {
    const rows = Array.from({ length: 40 }, (_, i) => ({ id: i, text: "r".repeat(300) }));
    const list = capResult({ items: rows }, { cls: "list", ref: R, hot: true }).value as { items: unknown[]; how: string };
    expect(list.items.length).toBeLessThan(25);
    expect(list.how).toBe(`${REF_HOW}, or cursor=${list.items.length}`);
    const content = Array.from({ length: 300 }, (_, i) => `${i}: ${"c".repeat(80)}`).join("\n");
    const read = capResult({ content }, { cls: "read", ref: R, hot: true }).value as { content: string; how: string };
    const served = read.content.split("\n").filter((l) => !l.startsWith("…[cut"));
    expect(read.how).toBe(`${REF_HOW}, or cursor=${served.length}`);
    expect(served[served.length - 1]?.startsWith(`${served.length - 1}: `)).toBe(true);
  });

  it("a non-hot cut never names full, cursor or max_chars", () => {
    for (const cls of ["get", "list", "other", "mutation"] as const) {
      const text = JSON.stringify(capResult({ rows: Array.from({ length: 900 }, (_, i) => ({ i, t: "z".repeat(40) })) }, { cls, ref: R }).value);
      expect(text, cls).not.toMatch(/full=|cursor=|max_chars/);
      expect(text).toContain(R);
    }
  });

  it("raw tools are never cut", () => {
    const huge = { text: "x".repeat(200000) };
    expect(capResult(huge, { cls: "raw", ref: R })).toEqual({ value: huge, truncated: false });
  });

  it("an explicit limit raises the read line cap up to 400 lines", () => {
    const content = Array.from({ length: 500 }, (_, i) => `l${i}`).join("\n");
    const out = capResult({ content }, { cls: "read", ref: R, limitLines: 300 });
    expect(((out.value as { content: string }).content.split("\n")).length).toBeLessThanOrEqual(301);
    expect(((out.value as { content: string }).content.split("\n")).length).toBeGreaterThan(200);
  });

  it("caps an error text at 400 tokens and points to the ref", () => {
    const r = capErrorText("e".repeat(20000), R);
    expect(r.cut).toBe(true);
    expect(tokensOf([{ type: "text", text: r.text }])).toBeLessThanOrEqual(ERROR_TOKENS);
    expect(r.text).toContain(R);
  });

  it("the emulated decompose receipt keeps every created task id (object or array root)", () => {
    const tasks = Array.from({ length: 7 }, (_, i) => ({ id: `CD-X-T0${i}`, contract: { task_id: "x" } }));
    expect((emulateLean("cardtask.decompose", { card_id: "CD-X", tasks }) as { ids: string[] }).ids).toHaveLength(7);
    expect(emulateLean("cardtask.decompose", tasks)).toEqual({ ok: true, n: 7, ids: tasks.map((t) => t.id) });
  });
});

function lcg(seed: number): () => number {
  let s = seed >>> 0;
  return () => ((s = (s * 1664525 + 1013904223) >>> 0) / 2 ** 32);
}

function randomValue(rnd: () => number, depth: number): unknown {
  const k = rnd();
  if (depth > 4 || k < 0.25) {
    const len = Math.floor(rnd() ** 3 * 8000);
    const lineLen = rnd() < 0.3 ? len + 1 : 10 + Math.floor(rnd() * 200);
    return `"${"a".repeat(lineLen)}\n`.repeat(Math.ceil(len / (lineLen + 2))).slice(0, len);
  }
  if (k < 0.35) return Math.floor(rnd() * 1e6);
  const width = Math.floor(rnd() * (depth === 0 ? 40 : 6));
  if (k < 0.65) return Array.from({ length: width }, () => randomValue(rnd, depth + 1));
  const o: Obj = {};
  for (let i = 0; i < Math.min(width, 12); i++) o[`k${i}`] = randomValue(rnd, depth + 1);
  return o;
}

describe("seeded fuzz", () => {
  it("no default result exceeds its visible budget or 1,500 tokens", { timeout: 20000 }, () => {
    const rnd = lcg(20261129);
    const classes: ToolClass[] = ["mutation", "get", "list", "search", "read", "exec", "other"];
    for (let i = 0; i < 210; i++) {
      const cls = classes[i % classes.length] as ToolClass;
      const value = randomValue(rnd, 0);
      const t = tokensOf(capResult(value, { cls, ref: R }).value);
      expect(t, `case ${i} ${cls}`).toBeLessThanOrEqual(Math.min(budget(cls, value), TOTAL_TOKENS));
    }
  });

  it("a deeply nested object still fits through the envelope", () => {
    let deep: unknown = "leaf".repeat(500);
    for (let i = 0; i < 60; i++) deep = { [`n${i}`]: deep, pad: i };
    expect(tokensOf(capResult(deep, { cls: "get", ref: R }).value)).toBeLessThanOrEqual(CLASS_BUDGETS.get.tokens);
  });
});
