// The canonical writing rule must stay short, name what it covers, and follow itself
// (CD-UKAR-STE100-DEFAULT, CT-STE-01). The shared STE lint (CT-STE-07) takes over the sentence check.
import { describe, expect, it } from "vitest";
import { AGENTS_DOC } from "./agents-doc.js";

function ruleSection(): string[] {
  const start = AGENTS_DOC.indexOf("## Writing rule (ASD-STE100, canonical)");
  expect(start).toBeGreaterThanOrEqual(0);
  const rest = AGENTS_DOC.slice(start).split("\n").slice(1);
  const end = rest.findIndex((l) => l.startsWith("## "));
  return rest.slice(0, end < 0 ? rest.length : end).filter((l) => l.trim() !== "");
}

describe("ukar://agents writing rule", () => {
  it("has at most 6 lines of text", () => {
    expect(ruleSection().length).toBeLessThanOrEqual(6);
  });

  it("names the six kinds of agent text it covers", () => {
    const text = ruleSection().join(" ");
    for (const kind of ["chat replies", "cards", "docs", "commit messages", "PR descriptions", "agent-to-agent messages"]) {
      expect(text).toContain(kind);
    }
  });

  it("states the limits, the English default and the user setting", () => {
    const text = ruleSection().join(" ");
    expect(text).toContain("20 words");
    expect(text).toContain("25 words");
    expect(text).toContain("STE is English");
    expect(text).toContain("user setting");
    expect(text).toContain("Reply in English, ASD-STE100, short sentences.");
  });

  it("says that other files point to it and carry no copy", () => {
    expect(ruleSection().join(" ")).toContain("carry no copy");
  });

  it("follows its own limit: no sentence has more than 25 words", () => {
    const sentences = ruleSection().join(" ").split(/(?<=[.!?:])\s+/);
    for (const s of sentences) {
      expect(s.split(/\s+/).filter(Boolean).length, s).toBeLessThanOrEqual(25);
    }
  });
});
