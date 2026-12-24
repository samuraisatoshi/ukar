// The TypeScript lint must give the same answers as the Go lint: both pass the same vector file
// (CD-UKAR-STE100-DEFAULT, CT-STE-07).
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { lint, limitOf } from "./lint.js";

interface Vector {
  name: string;
  text: string;
  sentences: string[];
  words: number[];
  kinds: string[];
  violations: { index: number; reason: string }[];
}

const path = new URL("../../../internal/domain/ste/testdata/vectors.json", import.meta.url);
const vectors = JSON.parse(readFileSync(path, "utf8")) as Vector[];

describe("ste lint vectors", () => {
  it("has at least 20 vectors", () => {
    expect(vectors.length).toBeGreaterThanOrEqual(20);
  });

  for (const v of vectors) {
    it(v.name, () => {
      const r = lint(v.text);
      expect(r.sentences.map((s) => s.text)).toEqual(v.sentences);
      expect(r.sentences.map((s) => s.words)).toEqual(v.words);
      expect(r.sentences.map((s) => s.kind)).toEqual(v.kinds);
      expect(r.violations).toEqual(v.violations);
    });
  }
});

describe("ste lint api", () => {
  it("reports ok for a short English sentence and not ok for Portuguese", () => {
    expect(lint("The tool reads one file.").ok).toBe(true);
    expect(lint("Não use esta tool.").ok).toBe(false);
  });

  it("has the limits of the rule", () => {
    expect(limitOf("procedure")).toBe(20);
    expect(limitOf("description")).toBe(25);
  });
});
