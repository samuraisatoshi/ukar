// CD-MCP-WIRE-PROBE-AT-START: the health call at connection start is the wire probe.
// Lean is selected before the first tool call when the core sends X-Ukar-Wire: v1.
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CoreClient } from "../coreClient.js";
import { normalizeToolName } from "./classes.js";
import type { ProfileSetting } from "./profile.js";
import { EpochReader, SessionCounter, epochDir } from "./sessionFiles.js";
import { runInToolCall } from "./toolCall.js";
import { ToolPolicy } from "./toolPolicy.js";
import type { TelemetryRecord, TelemetrySink } from "./telemetry.js";

class NullTelemetry implements TelemetrySink {
  write(_rec: TelemetryRecord): void {}
  logError(_tool: string, _session: string, _text: string): void {}
}

let home: string;

function clientFor(profile: ProfileSetting): CoreClient {
  const policy = new ToolPolicy({
    profile,
    counter: new SessionCounter(home),
    epochs: new EpochReader(epochDir(home, { UKAR_EPOCH_DIR: join(home, "epochs") })),
    telemetry: new NullTelemetry(),
    warn: () => {},
  });
  return new CoreClient("http://core.test", [], policy);
}

interface Core {
  /** Bodies of the tool calls, in order. */
  posts: Array<Record<string, unknown>>;
}

/** A fake core. wire: whether the answers carry X-Ukar-Wire: v1. health: how /health behaves. */
function fakeCore(opts: { wire: boolean; health?: "ok" | "down" | "hang" }): Core {
  const core: Core = { posts: [] };
  const headers = { get: (n: string): string | null => (opts.wire && n.toLowerCase() === "x-ukar-wire" ? "v1" : null) };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: { body?: string; signal?: AbortSignal }) => {
      if (String(url).endsWith("/health")) {
        if (opts.health === "down") throw new Error("connect ECONNREFUSED");
        if (opts.health === "hang") {
          return new Promise((_, reject) => init?.signal?.addEventListener("abort", () => reject(new Error("timeout"))));
        }
        return { ok: true, status: 200, headers, json: async () => ({ status: "ok" }), text: async () => "{}" };
      }
      // The start folder resolves to a workspace (the fail-closed guard needs one).
      if (String(url).endsWith("/tools/workspace.resolve-path")) {
        return { ok: true, status: 200, headers, json: async () => ({ workspace: { ID: "WS-T" } }), text: async () => "{}" };
      }
      core.posts.push(JSON.parse(init?.body ?? "{}") as Record<string, unknown>);
      return { ok: true, status: 200, headers, json: async () => ({ id: "CD-1", title: "t" }), text: async () => "{}" };
    }),
  );
  return core;
}

/** One lean-capable read, the way an MCP tool call reaches the client. */
function firstCardRead(client: CoreClient): Promise<unknown> {
  const ctx = { tool: normalizeToolName("kanban.card-get"), params: {}, ownKeys: new Set(["format"]) };
  return runInToolCall(ctx, () => client.callTool("kanban.card-get", { id: "CD-1" }));
}

/** The body of the card read; the client also posts a workspace lookup first. */
const cardPost = (core: Core): Record<string, unknown> | undefined => core.posts.find((p) => p.id === "CD-1");

beforeEach(() => {
  home = mkdtempSync(join(tmpdir(), "ukar-wire-probe-"));
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("the wire probe at connection start", () => {
  it("the first call is lean against a core that sends the header", async () => {
    const core = fakeCore({ wire: true });
    const client = clientFor("auto");
    expect(await client.health()).toBe(true);
    expect(client.toolPolicy.effectiveProfile()).toBe("lean");
    await firstCardRead(client);
    expect(cardPost(core)?.format).toBe("brief");
  });

  it("the first call is legacy against a core that does not send the header", async () => {
    const core = fakeCore({ wire: false });
    const client = clientFor("auto");
    expect(await client.health()).toBe(true);
    expect(client.toolPolicy.effectiveProfile()).toBe("legacy");
    await firstCardRead(client);
    expect(cardPost(core)).toBeDefined();
    expect(cardPost(core)?.format).toBeUndefined();
  });

  it("without the probe the first call stays legacy (the old behavior the probe fixes)", async () => {
    const core = fakeCore({ wire: true });
    await firstCardRead(clientFor("auto"));
    expect(cardPost(core)).toBeDefined();
    expect(cardPost(core)?.format).toBeUndefined();
  });

  it("an explicit profile setting wins over the probe, in both directions", async () => {
    fakeCore({ wire: true });
    const legacy = clientFor("legacy");
    await legacy.health();
    expect(legacy.toolPolicy.effectiveProfile()).toBe("legacy");

    fakeCore({ wire: false });
    const lean = clientFor("lean");
    await lean.health();
    expect(lean.toolPolicy.effectiveProfile()).toBe("lean");
  });

  it("a failed probe keeps legacy and never throws", async () => {
    fakeCore({ wire: true, health: "down" });
    const client = clientFor("auto");
    expect(await client.health()).toBe(false);
    expect(client.toolPolicy.effectiveProfile()).toBe("legacy");
  });

  it("a probe that hangs gives up at the timeout and keeps legacy", async () => {
    fakeCore({ wire: true, health: "hang" });
    const client = clientFor("auto");
    const t0 = Date.now();
    expect(await client.health(40)).toBe(false);
    expect(Date.now() - t0).toBeLessThan(1500);
    expect(client.toolPolicy.effectiveProfile()).toBe("legacy");
  });
});
