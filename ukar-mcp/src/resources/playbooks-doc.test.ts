import { describe, expect, it } from "vitest";
import { getPlaybookDoc, getPrincipleDoc, PRINCIPLE_DOCS, WORK_TYPES } from "./playbooks-doc.js";

describe("playbooks and atomic principles resources (CD-SWARM-05)", () => {
  it("serves every work-type playbook including real-surface-proof and principle-citation", () => {
    for (const wt of WORK_TYPES) {
      const doc = getPlaybookDoc(wt);
      expect(doc, wt).not.toBeNull();
      expect(doc).toContain("principle-citation");
    }
    expect(getPlaybookDoc("bug-fix")).toContain("repro-before-fix");
    expect(getPlaybookDoc("perf")).toContain("baseline-measured");
    expect(getPlaybookDoc("refactoring")).toContain("subtract-before-add");
    expect(getPlaybookDoc("security")).toContain("fail-closed-negative-test");
    expect(getPlaybookDoc("formal-spec")).toContain("negative-mutations");
    expect(getPlaybookDoc("shipping")).toContain("patch-id-anchoring");
    expect(getPlaybookDoc("shipping")).toContain("independent-judge");
    expect(getPlaybookDoc("unknown")).toBeNull();
  });

  it("serves every atomic principle document", () => {
    expect(Object.keys(PRINCIPLE_DOCS).length).toBeGreaterThanOrEqual(12);
    expect(getPrincipleDoc("attack-the-premise")).toContain("two consecutive failures");
    expect(getPrincipleDoc("measured-evidence-only")).toContain("measured");
    expect(getPrincipleDoc("never-block-on-the-human")).toContain("reversible work");
    expect(getPrincipleDoc("sequence-verifiable-units")).toContain("small verifiable units");
    expect(getPrincipleDoc("minimize-reader-load")).toContain("flat control flow");
    expect(getPrincipleDoc("unslop")).toContain("dead code");
    expect(getPrincipleDoc("nonexistent")).toBeNull();
  });
});
