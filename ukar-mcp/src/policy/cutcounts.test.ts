// CD-DEPLOY-MANIFEST-GET-BRIEF-CUT: a cut array always states its original and kept count.
// Case: deploy_manifest-get core-api dev showed 8 of 139 env_vars with no count beside the array.
import { describe, expect, it } from "vitest";
import { REF_HOW, capResult } from "./cap.js";

const R = "ref:art:0123456789abcdef0123456789abcdef";

type Cut = {
  env_vars: unknown[];
  env_vars_total: number;
  env_vars_shown: number;
  truncated: boolean;
  ref: string;
  how: string;
};

function manifest(n: number): Record<string, unknown> {
  return {
    service: "core-api",
    env: "dev",
    image: "europe-docker.pkg.dev/project/repo/core-api:1.2.3",
    env_vars: Array.from({ length: n }, (_, i) => ({ key: `ENV_KEY_${i}`, value: `value-${i}`, secret: i % 7 === 0 })),
    params: [],
    flags: [],
  };
}

describe("a cut array states its original and kept count", () => {
  it("a manifest with 139 env_vars on a get read says total 139 and the number shown", () => {
    const out = capResult(manifest(139), { cls: "get", ref: R });
    const v = out.value as Cut;
    expect(out.truncated).toBe(true);
    expect(v.env_vars_total).toBe(139);
    expect(v.env_vars_shown).toBe(v.env_vars.length);
    expect(v.env_vars_shown).toBeLessThan(139);
    expect(v.truncated).toBe(true);
    expect(v.ref).toBe(R);
    expect(v.how).toContain(REF_HOW);
  });

  it("a value inside its budget carries no count fields", () => {
    const out = capResult(manifest(2), { cls: "get", ref: R });
    expect(out.truncated).toBe(false);
    expect(JSON.stringify(out.value)).not.toContain("_total");
  });

  it("a second cut keeps the original total and updates the number shown", () => {
    const out = capResult(manifest(139), { cls: "get", ref: R, maxChars: 600 });
    const v = out.value as Cut;
    expect(v.env_vars_total).toBe(139);
    expect(v.env_vars_shown).toBe(v.env_vars.length);
  });

  it("a far-over answer keeps the original total through the coarse pass", () => {
    const out = capResult(manifest(5000), { cls: "get", ref: R });
    const v = out.value as Cut;
    expect(v.env_vars_total).toBe(5000);
    expect(v.env_vars_shown).toBe(v.env_vars.length);
  });

  it("a cut list names its row count under the items key", () => {
    const rows = Array.from({ length: 60 }, (_, i) => ({ id: `CD-${i}`, title: `card number ${i}` }));
    const wrapped = capResult({ items: rows }, { cls: "list", ref: R }).value as { items: unknown[]; items_total: number; items_shown: number };
    expect(wrapped.items_total).toBe(60);
    expect(wrapped.items_shown).toBe(wrapped.items.length);
    const bare = capResult(rows, { cls: "list", ref: R }).value as { items: unknown[]; items_total: number; items_shown: number };
    expect(bare.items_total).toBe(60);
    expect(bare.items_shown).toBe(bare.items.length);
  });
});

