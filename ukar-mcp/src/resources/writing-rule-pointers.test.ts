// Every place except the canonical section points to the Writing rule and carries no copy of its limits
// (CD-UKAR-STE100-DEFAULT, CT-STE-02, CT-STE-03, CT-STE-04, CT-STE-06).
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { AGENTS_DOC } from "./agents-doc.js";
import { OUTPUT_POLICY_DOC } from "./output-policy-doc.js";

const root = new URL("../../../", import.meta.url);
const read = (rel: string): string => readFileSync(new URL(rel, root), "utf8");
const POINTER = "Writing rule section";

describe("writing rule pointers", () => {
  it("AGENTS.md and CLAUDE.md point to the rule and carry no copy", () => {
    for (const file of ["AGENTS.md", "CLAUDE.md"]) {
      const text = read(file);
      expect(text, file).toContain(POINTER);
      expect(text, file).toContain("ukar://agents");
      expect(text, file).not.toContain("20 words");
    }
  });

  it("the first line of the session guardrails names the rule", () => {
    const first = read("scripts/hooks/context/guardrails.md").split("\n")[0];
    expect(first).toContain("ASD-STE100");
    expect(first).toContain("ukar://agents");
  });

  it("ukar://output-policy points to the canonical text", () => {
    expect(OUTPUT_POLICY_DOC).toContain("WRITING RULE");
    expect(OUTPUT_POLICY_DOC).toContain("ukar://agents");
    expect(OUTPUT_POLICY_DOC).not.toContain("20 words");
  });

  it("the git section applies the rule to commits and PR descriptions", () => {
    const git = AGENTS_DOC.slice(AGENTS_DOC.indexOf("## Git"));
    expect(git).toContain("commit messages and PR descriptions");
    expect(git).toContain("Add X (CD-XXX) or Fix Y (CD-XXX)");
  });

  it("the card and message guides point to the rule with no copy of the limits", () => {
    for (const [file, heading] of [["docs/oracle-guides/kanban-card.md", "## card-writing-rule"], ["docs/oracle-guides/a2a-shorthand.md", "## a2a-writing-rule"]]) {
      const text = read(file);
      const section = text.slice(text.indexOf(heading));
      expect(section, file).toContain("ukar://agents");
      expect(section, file).not.toContain("20 words");
    }
    expect(read("docs/oracle-guides/a2a-shorthand.md")).toContain("Reply in English, ASD-STE100, short sentences.");
  });

  it("the install guide names the rule and says how to switch the reply language", () => {
    const text = read("docs/Install.md");
    const section = text.slice(text.indexOf("## Reply language"));
    expect(section).toContain("ASD-STE100");
    expect(section).toContain("language");
    expect(section.split("\n").slice(1, 5).filter((l) => l.trim() !== "").length).toBeLessThanOrEqual(3);
  });

  it("the Oracle output-policy guide gives the short version in 3 to 6 lines and points to the canonical text", () => {
    const text = read("docs/oracle-guides/output-policy.md");
    const body = text.slice(text.indexOf("## writing-rule")).split("\n").slice(1);
    const end = body.findIndex((l) => l.startsWith("## "));
    const lines = body.slice(0, end < 0 ? body.length : end).filter((l) => l.trim() !== "");
    expect(lines.length).toBeGreaterThanOrEqual(3);
    expect(lines.length).toBeLessThanOrEqual(6);
    expect(lines.join(" ")).toContain("ukar://agents");
  });
});
