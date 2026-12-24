// The TypeScript strict lint must give the same answers as the Go strict lint: both pass the same vector file
// (CD-GROOMING-DET-STE-CHECK, task T01).
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { lint } from "./lint.js";
import { lintStrict, PARAGRAPH_LIMIT } from "./strict.js";

interface Mark {
  index: number;
  reason: string;
}

interface StrictVector {
  name: string;
  text: string;
  limit: number;
  violations: Mark[];
  notes: Mark[];
}

const dir = "../../../internal/domain/ste/testdata/";
const strictVectors = JSON.parse(readFileSync(new URL(`${dir}strict_vectors.json`, import.meta.url), "utf8")) as StrictVector[];
const oldVectors = JSON.parse(readFileSync(new URL(`${dir}vectors.json`, import.meta.url), "utf8")) as { name: string; text: string }[];

describe("ste strict lint vectors", () => {
  it("has at least 40 vectors", () => {
    expect(strictVectors.length).toBeGreaterThanOrEqual(40);
  });

  for (const v of strictVectors) {
    it(v.name, () => {
      const r = lintStrict(v.text, v.limit);
      expect(r.violations).toEqual(v.violations);
      expect(r.notes).toEqual(v.notes);
    });
  }
});

describe("ste strict lint api", () => {
  it("keeps the rules of lint for the text of each old vector", () => {
    for (const v of oldVectors) {
      const strict = lintStrict(v.text, 0).violations.filter((x) => x.reason === "too-long" || x.reason === "portuguese");
      expect(strict, v.name).toEqual(lint(v.text).violations);
    }
  });

  it("does not change lint: lint ignores the new rules", () => {
    for (const text of ["Don't use it.", "Use files, etc.", "Read the file and/or the log.", "One. Two. Three. Four. Five. Six. Seven."]) {
      expect(lint(text).ok, text).toBe(true);
    }
  });

  it("never blocks on a note", () => {
    const r = lintStrict("The file is written by the tool.");
    expect(r.notes).toHaveLength(1);
    expect(r.ok).toBe(true);
  });

  it("has the paragraph limit of the rule", () => {
    expect(PARAGRAPH_LIMIT).toBe(6);
  });
});
