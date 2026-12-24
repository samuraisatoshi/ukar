import { appendFileSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { SessionCounter, sessionFileName } from "./sessionFiles.js";

describe("sessionFileName", () => {
  it("replaces unsafe characters and rejects empty, . and ..", () => {
    expect(sessionFileName("opencode-a/b c")).toBe("opencode-a_b_c");
    for (const bad of ["", ".", ".."]) expect(sessionFileName(bad), JSON.stringify(bad)).toBe("_");
    expect(sessionFileName("../x")).toBe(".._x");
  });
});

describe("SessionCounter", () => {
  it("gives each call of two interleaved processes its own number", () => {
    const home = mkdtempSync(join(tmpdir(), "ukar-counter-"));
    const a = new SessionCounter(home);
    const b = new SessionCounter(home);
    const seen: Array<number | undefined> = [];
    for (let i = 0; i < 50; i++) seen.push(a.next("S"), b.next("S"));
    expect(seen).toEqual(Array.from({ length: 100 }, (_, i) => i + 1));
    expect(a.next("OTHER")).toBe(1);
  });

  it("answers undefined (unsure, so no dedupe) when the file is not record-aligned", () => {
    const home = mkdtempSync(join(tmpdir(), "ukar-counter-"));
    const c = new SessionCounter(home);
    c.next("S");
    appendFileSync(join(home, "session-calls", "S"), "x");
    expect(c.next("S")).toBeUndefined();
  });
});
