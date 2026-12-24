// The resource ukar://agents is built from docs/agent-rules/*.md, and the files follow the decided values
// (CD-AGENT-RULES-SINGLE-SOURCE, task T02).
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { AGENTS_DOC } from "../src/resources/agents-doc.js";
import { lint } from "../src/ste/lint.js";
import { AGENT_RULE_FILES, AGENTS_DOC_TITLE, buildAgentsDoc, renderAgentsDocModule } from "./agents-doc-build.js";

const root = new URL("../../", import.meta.url);
const readRule = (name: string): string => readFileSync(new URL(`docs/agent-rules/${name}`, root), "utf8");
const realFiles = (): Record<string, string> => Object.fromEntries(AGENT_RULE_FILES.map((n) => [n, readRule(n)]));

const fake = (): Record<string, string> =>
  Object.fromEntries(AGENT_RULE_FILES.map((n) => [n, `# Title of ${n}\n\n## Section of ${n}\nA line of ${n}.\n`]));

describe("buildAgentsDoc", () => {
  it("starts with the title and joins the files in the fixed order", () => {
    const doc = buildAgentsDoc(fake());
    expect(doc.startsWith(`${AGENTS_DOC_TITLE}\n\n`)).toBe(true);
    const at = AGENT_RULE_FILES.map((n) => doc.indexOf(`## Section of ${n}`));
    expect(at.every((i) => i > 0)).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
  });

  it("drops the title line of each file and keeps its sections", () => {
    const doc = buildAgentsDoc(fake());
    expect(doc).not.toContain("# Title of");
    expect(doc).toContain("## Section of git.md\nA line of git.md.");
  });

  it("ends with one new line and has one empty line between the files", () => {
    const doc = buildAgentsDoc(fake());
    expect(doc.endsWith("A line of git.md.\n")).toBe(true);
    expect(doc).toContain("A line of communication.md.\n\n## Section of tools-routing.md");
  });

  it("is the same for the same input and reads Windows line ends", () => {
    const crlf = Object.fromEntries(Object.entries(fake()).map(([k, v]) => [k, v.replace(/\n/g, "\r\n")]));
    expect(buildAgentsDoc(crlf)).toBe(buildAgentsDoc(fake()));
  });

  it("throws with the file name when a canonical file is missing", () => {
    const files = fake();
    delete files["design.md"];
    expect(() => buildAgentsDoc(files)).toThrow("design.md");
  });

  it("keeps a first line that is not a title", () => {
    const files = { ...fake(), "git.md": "No title here.\n" };
    expect(buildAgentsDoc(files)).toContain("No title here.");
  });
});

describe("renderAgentsDocModule", () => {
  it("marks the module as generated and exports AGENTS_DOC", () => {
    const mod = renderAgentsDocModule("a\nb\n");
    expect(mod).toContain("GENERATED from docs/agent-rules");
    expect(mod).toContain("Do not edit by hand");
    expect(mod).toContain("export const AGENTS_DOC = [");
  });

  it("round trips: the lines of the module give back the text", () => {
    const doc = 'A "quoted" line with a backtick ` and a back\\slash.\n\n## Heading\nLast line.\n';
    const lines = renderAgentsDocModule(doc)
      .split("\n")
      .filter((l) => l.startsWith('  "'))
      .map((l) => JSON.parse(l.slice(2, -1)) as string);
    expect(lines.join("\n")).toBe(doc);
  });
});

describe("ukar://agents is built from the canonical files", () => {
  it("the committed AGENTS_DOC equals the build from the real files", () => {
    expect(AGENTS_DOC).toBe(buildAgentsDoc(realFiles()));
  });

  it("the committed module is the rendering of the build, so nobody edited it by hand", () => {
    const committed = readFileSync(new URL("ukar-mcp/src/resources/agents-doc.ts", root), "utf8");
    expect(committed).toBe(renderAgentsDocModule(buildAgentsDoc(realFiles())));
  });
});

describe("the canonical rule files", () => {
  it.each([...AGENT_RULE_FILES])("%s has a title, a section and at most 540 lines", (name) => {
    const text = readRule(name);
    expect(text.startsWith("# ")).toBe(true);
    expect(text).toContain("\n## ");
    expect(text.split("\n").length).toBeLessThanOrEqual(540);
  });

  it.each([...AGENT_RULE_FILES])("%s passes the shared STE lint", (name) => {
    const report = lint(readRule(name));
    const bad = report.violations.map((v) => `${report.sentences[v.index]?.text ?? ""} [${v.reason}]`);
    expect(bad).toEqual([]);
    expect(report.sentences.length).toBeGreaterThan(0);
  });

  it("state the decided values: 540 lines, the commit format Add X (CD-XXX), and the trunk main", () => {
    const all = AGENT_RULE_FILES.map(readRule).join("\n");
    expect(all).toContain("540 lines");
    expect(all).toContain("Add X (CD-XXX) or Fix Y (CD-XXX)");
    expect(all).toContain("staging, and staging to main");
    expect(all).not.toContain("550");
    expect(all).not.toContain("<verb>(CD-XXX)");
    expect(all).not.toMatch(/\bmaster\b/);
  });

  it("no sentence appears in two canonical files", () => {
    const seen = new Map<string, string>();
    for (const name of AGENT_RULE_FILES) {
      for (const s of lint(readRule(name)).sentences) {
        const key = s.text.toLowerCase().replace(/\s+/g, " ").trim();
        if (key.split(" ").length < 6) continue;
        const first = seen.get(key);
        expect(first === undefined || first === name, `"${key}" is in ${first ?? ""} and in ${name}`).toBe(true);
        seen.set(key, name);
      }
    }
  });

  it("keep the rule families apart: each file holds its own sections", () => {
    expect(readRule("communication.md")).toContain("## Writing rule (ASD-STE100, canonical)");
    expect(readRule("tools-routing.md")).toContain("## MCP servers");
    expect(readRule("kanban-lifecycle.md")).toContain("## Quality gates");
    expect(readRule("design.md")).toContain("## Design");
    expect(readRule("git.md")).toContain("## Git");
  });
});
