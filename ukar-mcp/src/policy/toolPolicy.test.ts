import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CoreClient } from "../coreClient.js";
import type { McpToolError } from "../errors.js";
import { REF_HOW } from "./cap.js";
import { RAW_TOOLS, normalizeToolName } from "./classes.js";
import { DedupeStore } from "./dedupe.js";
import type { ProfileSetting } from "./profile.js";
import { EpochReader, SessionCounter, epochDir, sessionFileName } from "./sessionFiles.js";
import { FileTelemetry, type TelemetryRecord, type TelemetrySink } from "./telemetry.js";
import { runInToolCall } from "./toolCall.js";
import { ToolPolicy, type RefPut, type ToolPolicyDeps } from "./toolPolicy.js";
import { tokensOf } from "./tokens.js";

class MemoryTelemetry implements TelemetrySink {
  readonly records: TelemetryRecord[] = [];
  readonly errors: string[] = [];
  write(rec: TelemetryRecord): void {
    this.records.push(rec);
  }
  logError(_tool: string, _session: string, text: string): void {
    this.errors.push(text);
  }
}

/** Fake core ref store: ref.put keeps the text, read pages it by lines like ref_read. */
class FakeRefs {
  readonly texts = new Map<string, string>();
  readonly put: RefPut = async (text, kind) => {
    const ref = `ref:${kind}:${this.texts.size + 1}`;
    this.texts.set(ref, text);
    return ref;
  };
  read(ref: string, offset: number, limit: number): string[] {
    return (this.texts.get(ref) ?? "").split("\n").slice(offset, offset + limit);
  }
}

let home: string;
let tel: MemoryTelemetry;
let warnings: string[];
let refs: FakeRefs;
const epochs = (): string => epochDir(home, { UKAR_EPOCH_DIR: join(home, "epochs") });

function policy(profile: ProfileSetting = "lean", extra: Partial<ToolPolicyDeps> = {}): ToolPolicy {
  return new ToolPolicy({
    profile, counter: new SessionCounter(home), epochs: new EpochReader(epochs()), telemetry: tel,
    warn: (l) => void warnings.push(l), ...extra,
  });
}

type Send = (body: unknown) => Promise<unknown>;

function call(
  p: ToolPolicy, tool: string, body: unknown, send: Send,
  opts: { sid?: string; params?: Record<string, unknown>; own?: string[]; put?: RefPut | null } = {},
): Promise<unknown> {
  const ctx = { tool: normalizeToolName(tool), params: opts.params ?? {}, ownKeys: new Set(opts.own ?? []) };
  const put = opts.put === null ? undefined : (opts.put ?? refs.put);
  return runInToolCall(ctx, () => p.run(tool, body, opts.sid ?? "S1", send, put));
}

const echo = (result: unknown) => vi.fn(async (_b: unknown) => result);
const sentBody = (send: ReturnType<typeof echo>, i = 0): Record<string, unknown> =>
  send.mock.calls[i]?.[0] as Record<string, unknown>;
const bigList = (n: number) => ({ results: Array.from({ length: n }, (_, i) => ({ id: `c${i}`, content: "lorem ".repeat(60) })) });

beforeEach(() => {
  home = mkdtempSync(join(tmpdir(), "ukar-policy-"));
  tel = new MemoryTelemetry();
  warnings = [];
  refs = new FakeRefs();
});

describe("lean defaults", () => {
  it("injects receipt only for the receipt allowlist, brief for reads, nothing else", async () => {
    const p = policy();
    const cases: Array<[string, string | undefined]> = [
      ["cardtask.move", "receipt"], ["kanban.card-get", "brief"], ["deploy.manifest-add-param", undefined],
      ["system.bash", undefined], ["agent.inbox-drain", undefined],
    ];
    for (const [tool, want] of cases) {
      const s = echo({ ok: true });
      await call(p, tool, { id: "x" }, s, { own: tool === "kanban.card-get" ? ["format"] : [] });
      expect(sentBody(s).format, tool).toBe(want);
    }
  });

  it("keeps the caller's format and skips injection on full=true or a foreign own format", async () => {
    const p = policy();
    const s1 = echo({});
    await call(p, "file.read", { path: "a", format: "full" }, s1);
    expect(sentBody(s1).format).toBe("full");
    const s2 = echo({});
    await call(p, "file.read", { path: "a", full: true }, s2);
    expect(sentBody(s2).format).toBeUndefined();
    const s3 = echo({});
    await call(p, "domainmap.view-get", { name: "v" }, s3, { own: ["format"] });
    expect(sentBody(s3).format).toBeUndefined();
  });

  it("strips the proxy-only fresh and merges common params a forwarder dropped", async () => {
    const s = echo({});
    await call(policy(), "file.search", { path: "a", fresh: true }, s, { params: { cursor: 5, fresh: true } });
    expect(sentBody(s).fresh).toBeUndefined();
    expect(sentBody(s).cursor).toBe(5);
  });
});

describe("passthrough profiles", () => {
  it("legacy and auto-before-header send the exact original body and cut nothing", async () => {
    for (const profile of ["legacy", "auto"] as const) {
      const body = { query: "q", fresh: true };
      const s = echo(bigList(80));
      const out = await call(policy(profile), "rag.oracle-search", body, s, { params: { cursor: 3, full: true } });
      expect(s.mock.calls[0]?.[0], profile).toBe(body);
      expect(body).toEqual({ query: "q", fresh: true });
      expect(tokensOf(out)).toBe(tokensOf(bigList(80)));
    }
  });

  it("off is a pure passthrough with no telemetry; outside a tool call nothing changes", async () => {
    const body = { id: "T1" };
    const s = echo(bigList(80));
    await call(policy("off"), "rag.oracle-search", body, s);
    expect(s.mock.calls[0]?.[0]).toBe(body);
    expect(tel.records).toHaveLength(0);
    const s2 = echo(1);
    await policy().run("cardtask.move", body, "S1", s2);
    expect(s2.mock.calls[0]?.[0]).toBe(body);
  });
});

describe("capability detection (X-Ukar-Wire: v1)", () => {
  it("switches to lean from the next call after the header and falls back when it disappears", async () => {
    const p = policy("auto");
    const wire = (v1: boolean) => vi.fn(async (_b: unknown) => {
      p.observeWire(v1);
      return { ok: true };
    });
    const sends = [wire(true), wire(false), echo({ ok: true })];
    for (const s of sends) await call(p, "cardtask.move", { id: "T" }, s);
    expect(sends.map((s) => sentBody(s).format)).toEqual([undefined, "receipt", undefined]);
    expect(tel.records.map((r) => r.profile)).toEqual(["legacy", "lean", "legacy"]);
  });

  it("an explicit profile wins in both directions", async () => {
    const lean = policy("lean");
    lean.observeWire(false);
    const s1 = echo({ ok: true });
    await call(lean, "cardtask.move", { id: "T" }, s1);
    expect(sentBody(s1).format).toBe("receipt");
    const legacy = policy("legacy");
    legacy.observeWire(true);
    const s2 = echo({ ok: true });
    await call(legacy, "cardtask.move", { id: "T" }, s2);
    expect(sentBody(s2).format).toBeUndefined();
  });
});

describe("safe dedupe (core-confirmed only)", () => {
  const readBody = { path: "src/a.ts", offset: 1, limit: 50 };
  const full = (hash: string) => ({ path: "src/a.ts", content: "1: a\n2: b", hash });
  const filler = async (p: ToolPolicy, n: number) => {
    for (let i = 0; i < n; i++) await call(p, "kanban.card-get", { id: `F${i}` }, echo({ id: i }));
  };

  it("answers a stub when the core confirms the hash within 10 calls", async () => {
    const p = policy();
    await call(p, "file.read", readBody, echo(full("h1")));
    const s = echo({ unchanged: true, hash: "h1" });
    const out = await call(p, "file.read", readBody, s);
    expect(sentBody(s).if_hash).toBe("h1");
    expect(out).toEqual({ unchanged: true, same_as_call: 1, hash: "h1" });
    expect(tel.records[1]?.deduped).toBe(true);
  });

  it("returns the full result when the core says changed (edit or outside write)", async () => {
    const p = policy();
    await call(p, "file.read", readBody, echo(full("h1")));
    await call(p, "file.edit-lines", { path: "src/a.ts" }, echo({ ok: true }));
    expect(await call(p, "file.read", readBody, echo(full("h2")))).toEqual(full("h2"));
  });

  it("no if_hash for another session, a new epoch, call 11, fresh=true or an unsure counter", async () => {
    const p = policy();
    await call(p, "file.read", readBody, echo(full("h1")));
    const other = echo(full("h1"));
    await call(p, "file.read", readBody, other, { sid: "S2" });
    const fresh = echo(full("h1"));
    await call(p, "file.read", { ...readBody, fresh: true }, fresh);
    mkdirSync(epochs(), { recursive: true });
    writeFileSync(join(epochs(), sessionFileName("S1")), "1\n");
    const epoch = echo(full("h1"));
    await call(p, "file.read", readBody, epoch);
    const unsure = policy("lean", { counter: { next: () => undefined } });
    await call(unsure, "file.read", readBody, echo(full("h1")));
    const s = echo(full("h1"));
    await call(unsure, "file.read", readBody, s);
    for (const x of [other, fresh, epoch, s]) expect(sentBody(x).if_hash).toBeUndefined();
  });

  it("stubs at call 10 and sends no if_hash at call 11", async () => {
    const p = policy();
    await call(p, "file.read", readBody, echo(full("h1")));
    await filler(p, 8);
    expect(await call(p, "file.read", readBody, echo({ unchanged: true, hash: "h1" }))).toMatchObject({ unchanged: true });
    const at11 = echo(full("h1"));
    await call(p, "file.read", readBody, at11);
    expect(sentBody(at11).if_hash).toBeUndefined();
  });

  it("never stubs a search: a repeat always reaches the core", async () => {
    const p = policy();
    const s = echo({ matches: [{ line: 1 }] });
    await call(p, "file.search", { path: "a", pattern: "x" }, s);
    await call(p, "file.search", { path: "a", pattern: "x" }, s);
    expect(s).toHaveBeenCalledTimes(2);
  });
});

describe("cuts go to a ref (no data loss)", () => {
  it("BLOCKER 1: a cut on a tool without common params carries a ref and ref_read recovers every byte", async () => {
    const raw = bigList(90);
    const out = (await call(policy(), "deploy.manifest-list", {}, echo(raw))) as Record<string, unknown>;
    expect(out.truncated).toBe(true);
    expect(out.how).toBe(REF_HOW);
    const ref = out.ref as string;
    const lines: string[] = [];
    for (let off = 0; ; off += 120) {
      const page = refs.read(ref, off, 120);
      if (page.length === 0) break;
      lines.push(...page);
    }
    expect(JSON.parse(lines.join("\n"))).toEqual(raw);
  });

  it("a hot tool cut may name its cursor; ref.put failing means no cut and ref_failed", async () => {
    const out = (await call(policy(), "rag.oracle-search", { query: "q" }, echo(bigList(60)))) as { how: string };
    expect(out.how).toBe(`${REF_HOW}, or cursor=10`);
    const fail: RefPut = async () => { throw new Error("store down"); };
    const raw = bigList(60);
    expect(await call(policy(), "rag.oracle-search", { query: "q" }, echo(raw), { put: fail })).toBe(raw);
    expect(tel.records[1]?.ref_failed).toBe(true);
    expect(await call(policy(), "rag.oracle-search", { query: "q" }, echo(raw), { put: null })).toBe(raw);
  });

  it("BLOCKER 2: a core decompose receipt with 7 task ids comes back whole", async () => {
    const receipt = { ok: true, id: "CD-X", n: 7, rev: "r9", ids: Array.from({ length: 7 }, (_, i) => `CD-UKAR-RECEIPT-REFERENCE-CONTRACT-T0${i + 1}`) };
    expect(await call(policy(), "cardtask.decompose", { card_id: "CD-X" }, echo(receipt))).toEqual(receipt);
  });

  it("BLOCKER 3: agent_inbox-drain and every raw tool return their full content", async () => {
    const content = { messages: Array.from({ length: 200 }, (_, i) => ({ from: "a", text: `msg ${i} ${"x".repeat(300)}` })) };
    for (const tool of [...RAW_TOOLS, "handoff_generate", "pty_session-read"]) {
      expect(await call(policy(), tool, {}, echo(content)), tool).toBe(content);
    }
    expect(refs.texts.size).toBe(0);
  });
});

describe("errors", () => {
  const longError = (): McpToolError => ({ isError: true, content: [{ type: "text", text: `request error (HTTP 400): ${"bad ".repeat(3000)}` }] });

  it("an error over 400 tokens shows its head plus a ref that holds the full text", async () => {
    const err = longError();
    const out = (await call(policy(), "file.read", { path: "a" }, echo(err))) as McpToolError;
    expect(tokensOf(out.content)).toBeLessThanOrEqual(400);
    const ref = /ref:file_read:\d+/.exec(out.content[0]?.text ?? "")?.[0] ?? "";
    expect(refs.texts.get(ref)).toBe(err.content[0]?.text);
  });

  it("ref.put failing keeps the whole error and records ref_failed", async () => {
    const err = longError();
    const fail: RefPut = async () => { throw new Error("down"); };
    expect(await call(policy(), "file.read", { path: "a" }, echo(err), { put: fail })).toBe(err);
    expect(tel.records[0]?.ref_failed).toBe(true);
  });

  it("the proxy log keeps tool, size and sha256 of an error, never its text", () => {
    new FileTelemetry(home).logError("file_read", "S1", "SECRET-ERROR-TEXT");
    const day = new Date().toISOString().slice(0, 10).replace(/-/g, "");
    const line = readFileSync(join(home, "logs", `ukar-mcp-proxy-${day}.log`), "utf8");
    expect(line).not.toContain("SECRET");
    expect(JSON.parse(line)).toMatchObject({ tool: "file_read", size: 17, sha256: expect.stringMatching(/^[0-9a-f]{64}$/) });
  });
});

describe("telemetry and fail open", () => {
  it("writes one line per call without content or argument values", async () => {
    await call(policy(), "file.read", { path: "secret/path.ts" }, echo({ content: "TOPSECRET" }));
    const rec = tel.records[0] as TelemetryRecord;
    expect(Object.keys(rec).sort()).toEqual(
      ["bytes", "class", "deduped", "error", "ms", "profile", "ref_failed", "session", "tokens", "tool", "truncated", "ts"].sort(),
    );
    expect(JSON.stringify(rec)).not.toMatch(/TOPSECRET|secret\/path/);
  });

  it("an exception before or after the call returns the core result unchanged", async () => {
    const raw = bigList(90);
    const broken = policy("lean", { counter: { next: () => { throw new Error("disk full"); } } });
    const body = { query: "q" };
    const s = echo(raw);
    expect(await call(broken, "rag.oracle-search", body, s)).toBe(raw);
    expect(s.mock.calls[0]?.[0]).toBe(body);
    const store = new DedupeStore();
    store.set = () => { throw new Error("store broken"); };
    expect(await call(policy("lean", { store }), "file.read", { path: "a" }, echo(raw))).toBe(raw);
    expect(warnings.join("\n")).toMatch(/disk full[\s\S]*store broken/);
  });
});

describe("CoreClient seam", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("feeds X-Ukar-Wire to the policy and stores a cut with POST /tools/ref.put", async () => {
    const urls: string[] = [];
    const bodies: Array<Record<string, unknown>> = [];
    let header = true;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init?: { body?: string }) => {
      urls.push(url);
      const body = init?.body ? (JSON.parse(init.body) as Record<string, unknown>) : {};
      bodies.push(body);
      const headers = header ? { "X-Ukar-Wire": "v1" } : {};
      const reply = url.endsWith("/tools/workspace.resolve-path") ? { workspace: { ID: "WS-T" } }
        : url.endsWith("/tools/ref.put") ? { ref: "ref:x:1", size: 1, lines: 1 } : body.id === "L" ? bigList(90) : { ok: true };
      return new Response(JSON.stringify(reply), { status: 200, headers });
    }));
    const client = new CoreClient("http://core.test", [], policy("auto"));
    const run = (tool: string, id: string) => runInToolCall({ tool, params: {}, ownKeys: new Set() }, () =>
      client.callTool(tool.replace("_", "."), { id }));
    await run("cardtask_move", "T1");
    await run("cardtask_move", "T1");
    const cut = (await run("deploy_manifest-list", "L")) as Record<string, unknown>;
    header = false;
    await run("cardtask_move", "T1");
    await run("cardtask_move", "T1");
    expect(bodies.filter((b) => b.id === "T1").map((b) => b.format)).toEqual([undefined, "receipt", "receipt", undefined]);
    expect(urls.some((u) => u.endsWith("/tools/ref.put"))).toBe(true);
    expect(cut).toMatchObject({ truncated: true, ref: "ref:x:1" });
  });
});

describe("context-epoch re-anchor", () => {
  it("attaches _reanchor once per epoch change and skips repeats", async () => {
    let ep = 1;
    const reanchor = vi.fn(async () => ({ kanban_rule: "Verify with kanban_card-get.", live_cards: ["CD-1:doing"] }));
    const p = policy("lean", { epochs: { read: () => ep }, reanchor });
    const first = (await call(p, "kanban.card-get", { id: "CD-1" }, echo({ id: "CD-1" }))) as Record<string, unknown>;
    expect(first._reanchor).toEqual({ kanban_rule: "Verify with kanban_card-get.", live_cards: ["CD-1:doing"] });
    const second = (await call(p, "kanban.card-get", { id: "CD-1" }, echo({ id: "CD-1" }))) as Record<string, unknown>;
    expect(second._reanchor).toBeUndefined();
    ep = 2;
    const third = (await call(p, "kanban.card-get", { id: "CD-1" }, echo({ id: "CD-1" }))) as Record<string, unknown>;
    expect(third._reanchor).toBeDefined();
    expect(reanchor).toHaveBeenCalledTimes(2);
  });

  it("attaches _reanchor on hookless anchor tools once per TTL window", async () => {
    let now = 1000;
    const reanchor = vi.fn(async () => ({ kanban_rule: "Verify with kanban_card-get." }));
    const p = policy("lean", {
      epochs: { read: () => 0 },
      reanchor,
      reanchorTtlMs: 60_000,
      clock: () => now,
    });
    const r1 = (await call(p, "kanban.next-step", { id: "CD-1" }, echo({ ok: true }))) as Record<string, unknown>;
    expect(r1._reanchor).toBeDefined();
    now += 10_000;
    const r2 = (await call(p, "kanban.next-step", { id: "CD-1" }, echo({ ok: true }))) as Record<string, unknown>;
    expect(r2._reanchor).toBeUndefined();
    now += 60_000;
    const r3 = (await call(p, "context.compact-resume", { workspace_id: "ukar" }, echo({ ok: true }))) as Record<string, unknown>;
    expect(r3._reanchor).toBeDefined();
    expect(reanchor).toHaveBeenCalledTimes(2);
  });

  it("fails open and skips strings, arrays, errors, and raw tools", async () => {
    const boom = vi.fn(async () => { throw new Error("core down"); });
    const p = policy("lean", { epochs: { read: () => 1 }, reanchor: boom });
    const ok = await call(p, "kanban.card-get", { id: "CD-1" }, echo({ id: "CD-1" }));
    expect(ok).toEqual({ id: "CD-1" });
    expect(await call(p, "kanban.card-get", {}, echo("plain"))).toBe("plain");
    expect(await call(p, "kanban.card-get", {}, echo([1, 2]))).toEqual([1, 2]);
    const errOut: McpToolError = { isError: true, content: [{ type: "text", text: "nope" }] };
    expect(await call(p, "kanban.card-get", {}, echo(errOut))).toBe(errOut);
    expect(await call(p, "agent.inbox-drain", {}, echo({ messages: [] }))).toEqual({ messages: [] });
    expect(boom).toHaveBeenCalledTimes(1);
  });
});
