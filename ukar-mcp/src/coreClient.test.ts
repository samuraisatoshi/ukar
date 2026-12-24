/**
 * Unit tests for CoreClient and error mapping.
 * fetch is mocked via vi.stubGlobal — no real HTTP calls are made.
 */

import { describe, it, expect, vi, afterEach } from "vitest";
import { CoreClient } from "./coreClient.js";
import { isMcpToolError } from "./errors.js";

// ---------------------------------------------------------------------------
// fetch mock helpers
// ---------------------------------------------------------------------------

function mockFetch(status: number, body: unknown): void {
  const responseText = typeof body === "string" ? body : JSON.stringify(body);
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({
      ok: status >= 200 && status < 300,
      status,
      text: () => Promise.resolve(responseText),
      json: () => Promise.resolve(body),
    } as Partial<Response>),
  );
}

function mockFetchError(message: string): void {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockRejectedValue(new Error(message)),
  );
}

// ---------------------------------------------------------------------------
// health()
// ---------------------------------------------------------------------------

describe("CoreClient.health", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("returns true when core responds 200", async () => {
    mockFetch(200, { status: "ok" });
    const client = new CoreClient("http://fake:8080");
    expect(await client.health()).toBe(true);
  });

  it("returns false when core responds non-200", async () => {
    mockFetch(503, "service unavailable");
    const client = new CoreClient("http://fake:8080");
    expect(await client.health()).toBe(false);
  });

  it("returns false when fetch throws (network error)", async () => {
    mockFetchError("ECONNREFUSED");
    const client = new CoreClient("http://fake:8080");
    expect(await client.health()).toBe(false);
  });
});

// ---------------------------------------------------------------------------
// callTool() — URL and request body construction
// ---------------------------------------------------------------------------

describe("CoreClient.callTool URL and body", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("calls POST to the correct URL", async () => {
    mockFetch(200, { ok: true });
    const fetchSpy = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: () => Promise.resolve("{}"),
      json: () => Promise.resolve({ ok: true }),
    } as Partial<Response>);
    vi.stubGlobal("fetch", fetchSpy);

    const client = new CoreClient("http://core:9000");
    await client.callTool("domainmap.context-brief", { workspace_id: "ws" });

    expect(fetchSpy).toHaveBeenCalledWith(
      "http://core:9000/tools/domainmap.context-brief",
      expect.objectContaining({
        method: "POST",
        headers: expect.objectContaining({ "Content-Type": "application/json" }),
        body: JSON.stringify({ workspace_id: "ws" }),
      }),
    );

  });

  it("returns parsed JSON on success", async () => {
    const payload = { total_entities: 42, total_relations: 7 };
    mockFetch(200, payload);
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.context-brief", { workspace_id: "ws" });
    expect(result).toEqual(payload);
  });
});

// ---------------------------------------------------------------------------
// callTool() — error mapping
// ---------------------------------------------------------------------------

describe("CoreClient.callTool error mapping", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("maps 404 to McpToolError with status in message", async () => {
    mockFetch(404, { error: "not found" });
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.where-is", { workspace_id: "ws", fqn: "x" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/404/);
    }
  });

  it("maps 409 ErrTypeCheckRequired verbatim", async () => {
    mockFetch(409, { error: "domainmap: type-check extraction required" });
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.implementors", { workspace_id: "ws", interface_fqn: "i" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/type-check/);
    }
  });

  it("maps 501 to 'not supported'", async () => {
    mockFetch(501, { error: "federate not supported" });
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.federate", { workspace_id: "ws" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toBe("not supported by this ukar-core installation");
    }
  });

  it("maps 500 to server error", async () => {
    mockFetch(500, { error: "internal server error" });
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.analyze", { workspace_id: "ws", root: "/" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/500/);
    }
  });

  it("maps network error to McpToolError with cause message", async () => {
    mockFetchError("connect ECONNREFUSED 127.0.0.1:8080");
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.context-brief", { workspace_id: "ws" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/network error/);
      expect(result.content[0].text).toMatch(/ECONNREFUSED/);
    }
  });

  it("extracts error message from JSON error body", async () => {
    mockFetch(400, { error: "workspace_id is required" });
    const client = new CoreClient("http://fake:8080");
    const result = await client.callTool("domainmap.entity-list", { workspace_id: "ws" });
    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/workspace_id is required/);
    }
  });
});

// ---------------------------------------------------------------------------
// Error type guards
// ---------------------------------------------------------------------------

describe("isMcpToolError", () => {
  it("returns true for McpToolError", () => {
    expect(
      isMcpToolError({ isError: true, content: [{ type: "text", text: "oops" }] }),
    ).toBe(true);
  });

  it("returns false for a success response", () => {
    expect(isMcpToolError({ total_entities: 5 })).toBe(false);
  });

  it("returns false for null", () => {
    expect(isMcpToolError(null)).toBe(false);
  });
});

// ---------------------------------------------------------------------------
// #workspace() resolution caching (CD-MCP-WORKSPACE-RESOLVE-NEGATIVE-CACHE)
//
// Regression coverage for the bug: an unresolved workspace.resolve-path
// attempt must NOT be latched permanently — the next callTool() call must
// retry it, so a workspace registered mid-session (e.g. by a sibling
// process) becomes resolvable without restarting the MCP server. A
// successful resolution still caches (no repeat POSTs), and concurrent
// callers share one in-flight resolution instead of firing duplicates.
// ---------------------------------------------------------------------------

type ResolvePathResponse = { disambiguation_required?: boolean; workspace?: { ID: string } | null };

function routedFetch(resolvePathResponses: ResolvePathResponse[]) {
  let resolveCallCount = 0;
  const fetchSpy = vi.fn().mockImplementation((url: string) => {
    if (url.endsWith("/tools/workspace.resolve-path")) {
      const resp = resolvePathResponses[Math.min(resolveCallCount, resolvePathResponses.length - 1)];
      resolveCallCount += 1;
      return Promise.resolve({
        ok: true,
        status: 200,
        text: () => Promise.resolve(JSON.stringify(resp)),
        json: () => Promise.resolve(resp),
      } as Partial<Response>);
    }
    return Promise.resolve({
      ok: true,
      status: 200,
      text: () => Promise.resolve("{}"),
      json: () => Promise.resolve({ ok: true }),
    } as Partial<Response>);
  });
  vi.stubGlobal("fetch", fetchSpy);
  return fetchSpy;
}

function wsHeader(call: unknown[]): string | undefined {
  const init = call[1] as RequestInit;
  return (init.headers as Record<string, string>)["X-Ukar-Workspace"];
}

describe("CoreClient workspace resolution caching", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("retries resolution on the next call after an unresolved attempt — no permanent negative cache", async () => {
    const fetchSpy = routedFetch([
      { workspace: null }, // 1st: not yet registered
      { workspace: { ID: "WS-A" } }, // 2nd: registered meanwhile
    ]);
    const client = new CoreClient("http://fake:8080");

    const first = await client.callTool("some.tool", {});
    await client.callTool("some.tool", {});

    // The unresolved first call is refused (fail closed); the second resolves and goes out.
    expect(isMcpToolError(first)).toBe(true);
    const toolCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/some.tool"));
    expect(toolCalls.length).toBe(1);
    expect(wsHeader(toolCalls[0])).toBe("WS-A");
  });

  it("caches a successful resolution — does not re-POST workspace.resolve-path afterwards", async () => {
    const fetchSpy = routedFetch([{ workspace: { ID: "WS-A" } }]);
    const client = new CoreClient("http://fake:8080");

    await client.callTool("some.tool", {});
    await client.callTool("some.tool", {});

    const resolveCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/workspace.resolve-path"));
    expect(resolveCalls.length).toBe(1);
  });

  it("dedups concurrent resolution attempts into a single workspace.resolve-path request", async () => {
    const fetchSpy = routedFetch([{ workspace: { ID: "WS-A" } }]);
    const client = new CoreClient("http://fake:8080");

    await Promise.all([
      client.callTool("a.tool", {}),
      client.callTool("b.tool", {}),
    ]);

    const resolveCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/workspace.resolve-path"));
    expect(resolveCalls.length).toBe(1);
    const aCall = fetchSpy.mock.calls.find((c) => (c[0] as string).endsWith("/tools/a.tool"))!;
    const bCall = fetchSpy.mock.calls.find((c) => (c[0] as string).endsWith("/tools/b.tool"))!;
    expect(wsHeader(aCall)).toBe("WS-A");
    expect(wsHeader(bCall)).toBe("WS-A");
  });

  it("does not cache when workspace.resolve-path itself throws (network error) — retries next call", async () => {
    let call = 0;
    const fetchSpy = vi.fn().mockImplementation((url: string) => {
      if (url.endsWith("/tools/workspace.resolve-path")) {
        call += 1;
        if (call === 1) return Promise.reject(new Error("ECONNREFUSED"));
        const resp = { workspace: { ID: "WS-B" } };
        return Promise.resolve({
          ok: true,
          status: 200,
          text: () => Promise.resolve(JSON.stringify(resp)),
          json: () => Promise.resolve(resp),
        } as Partial<Response>);
      }
      return Promise.resolve({
        ok: true,
        status: 200,
        text: () => Promise.resolve("{}"),
        json: () => Promise.resolve({ ok: true }),
      } as Partial<Response>);
    });
    vi.stubGlobal("fetch", fetchSpy);
    const client = new CoreClient("http://fake:8080");

    const first = await client.callTool("some.tool", {});
    await client.callTool("some.tool", {});

    // The unresolved first call is refused before it reaches the core (fail closed).
    expect(isMcpToolError(first)).toBe(true);
    const toolCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/some.tool"));
    expect(toolCalls.length).toBe(1);
    expect(wsHeader(toolCalls[0])).toBe("WS-B");
  });
});

// ---------------------------------------------------------------------------
// Fail-closed guard (CD-WORKSPACE-GLOBAL-PIN): no workspace, no scoped call.
// ---------------------------------------------------------------------------

describe("CoreClient fail-closed workspace guard", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("refuses a scoped call when the start folder resolves to no workspace, and names the folder", async () => {
    const fetchSpy = routedFetch([{ workspace: null }]);
    const client = new CoreClient("http://fake:8080");

    const result = await client.callTool("kanban.card-create", { title: "x" });

    expect(isMcpToolError(result)).toBe(true);
    if (isMcpToolError(result)) {
      expect(result.content[0].text).toMatch(/workspace not resolved/);
      expect(result.content[0].text).toContain(process.cwd());
      expect(result.content[0].text).toMatch(/workspace_register/);
    }
    const sent = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/kanban.card-create"));
    expect(sent.length).toBe(0);
  });

  it("sends a scoped call that names its workspace_id, even when the folder resolves to none", async () => {
    const fetchSpy = routedFetch([{ workspace: null }]);
    const client = new CoreClient("http://fake:8080");

    await client.callTool("kanban.card-list", { workspace_id: "WS-X" });

    const sent = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/kanban.card-list"));
    expect(sent.length).toBe(1);
  });

  it("sends a workspace-free call such as workspace.register with no workspace", async () => {
    const fetchSpy = routedFetch([{ workspace: null }]);
    const client = new CoreClient("http://fake:8080");

    await client.callTool("workspace.register", { directory: "/tmp/p" });
    await client.callToolGet("healthcheck");

    expect(fetchSpy.mock.calls.some((c) => (c[0] as string).endsWith("/tools/workspace.register"))).toBe(true);
    expect(fetchSpy.mock.calls.some((c) => (c[0] as string).includes("/tools/healthcheck"))).toBe(true);
  });

  it("refuses a scoped workspace.* write such as workspace.kb-add when no workspace resolves (exact free list)", async () => {
    const fetchSpy = routedFetch([{ workspace: null }]);
    const client = new CoreClient("http://fake:8080");

    const result = await client.callTool("workspace.kb-add", { problem: "p", solution: "s" });

    expect(isMcpToolError(result)).toBe(true);
    expect(fetchSpy.mock.calls.some((c) => (c[0] as string).endsWith("/tools/workspace.kb-add"))).toBe(false);
  });

  it("refuses a scoped GET when no workspace resolves", async () => {
    routedFetch([{ workspace: null }]);
    const client = new CoreClient("http://fake:8080");

    const result = await client.callToolGet("kanban.board-view");

    expect(isMcpToolError(result)).toBe(true);
  });
});

describe("CoreClient workspace resolution — UKAR_WORKSPACE_ID env override", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("uses the env override and never calls workspace.resolve-path", async () => {
    vi.stubEnv("UKAR_WORKSPACE_ID", "WS-ENV");
    vi.resetModules();
    const { CoreClient: FreshCoreClient } = await import("./coreClient.js");

    const fetchSpy = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: () => Promise.resolve("{}"),
      json: () => Promise.resolve({ ok: true }),
    } as Partial<Response>);
    vi.stubGlobal("fetch", fetchSpy);

    const client = new FreshCoreClient("http://fake:8080");
    await client.callTool("some.tool", {});

    const resolveCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/workspace.resolve-path"));
    expect(resolveCalls.length).toBe(0);
    expect(wsHeader(fetchSpy.mock.calls[0])).toBe("WS-ENV");

    vi.resetModules();
  });
});

// ---------------------------------------------------------------------------
// Explicit workspace forwarding, MCP roots fallback & invalidation
// ---------------------------------------------------------------------------

describe("CoreClient explicit workspace header and MCP roots fallback", () => {
  afterEach(() => vi.unstubAllGlobals());

  function mockResolveByPath(map: Record<string, string | null>) {
    const fetchSpy = vi.fn().mockImplementation((url: string, init?: RequestInit) => {
      if (url.endsWith("/tools/workspace.resolve-path")) {
        const body = JSON.parse(String(init?.body ?? "{}")) as { path?: string };
        const id = body.path ? (map[body.path] ?? null) : null;
        const resp = id ? { workspace: { ID: id } } : { workspace: null };
        return Promise.resolve({
          ok: true,
          status: 200,
          text: () => Promise.resolve(JSON.stringify(resp)),
          json: () => Promise.resolve(resp),
        } as Partial<Response>);
      }
      return Promise.resolve({
        ok: true,
        status: 200,
        text: () => Promise.resolve("{}"),
        json: () => Promise.resolve({ ok: true }),
      } as Partial<Response>);
    });
    vi.stubGlobal("fetch", fetchSpy);
    return fetchSpy;
  }

  it("forwards explicit workspace_id as X-Ukar-Workspace in POST and GET when unbound", async () => {
    const fetchSpy = mockResolveByPath({});
    const client = new CoreClient("http://fake:8080");

    await client.callTool("kanban.card-list", { workspace_id: "WS-X" });
    await client.callToolGet("kanban.board-view", { workspace_id: "WS-Y" });

    const postCall = fetchSpy.mock.calls.find((c) => (c[0] as string).endsWith("/tools/kanban.card-list"))!;
    const getCall = fetchSpy.mock.calls.find((c) => (c[0] as string).includes("/tools/kanban.board-view"))!;
    expect(wsHeader(postCall)).toBe("WS-X");
    expect(wsHeader(getCall)).toBe("WS-Y");
  });

  it("keeps bound cwd workspace as X-Ukar-Workspace when body names a different workspace_id", async () => {
    const fetchSpy = mockResolveByPath({ [process.cwd()]: "WS-A" });
    const client = new CoreClient("http://fake:8080");

    await client.callTool("kanban.card-move", { id: "CD-1", to: "done", workspace_id: "WS-B" });

    const moveCall = fetchSpy.mock.calls.find((c) => (c[0] as string).endsWith("/tools/kanban.card-move"))!;
    expect(wsHeader(moveCall)).toBe("WS-A");
  });

  it("resolves and caches workspace from a single resolvable MCP root when cwd is unresolved", async () => {
    const fetchSpy = mockResolveByPath({ "/repo/alpha": "WS-ALPHA" });
    const client = new CoreClient("http://fake:8080");
    client.setRootsProvider(async () => ["/repo/alpha"]);

    await client.callTool("kanban.sprint-get", { id: "SP-1" });
    await client.callTool("kanban.sprint-get", { id: "SP-2" });

    const toolCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/kanban.sprint-get"));
    expect(toolCalls.length).toBe(2);
    expect(wsHeader(toolCalls[0]!)).toBe("WS-ALPHA");
    expect(wsHeader(toolCalls[1]!)).toBe("WS-ALPHA");
    const resolveCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/workspace.resolve-path"));
    // One cwd check + one root check, then cached.
    expect(resolveCalls.length).toBe(2);
  });

  it("fails closed when MCP roots resolve to multiple distinct workspaces", async () => {
    const fetchSpy = mockResolveByPath({
      "/repo/alpha": "WS-ALPHA",
      "/repo/beta": "WS-BETA",
    });
    const client = new CoreClient("http://fake:8080");
    client.setRootsProvider(async () => ["/repo/alpha", "/repo/beta"]);

    const result = await client.callTool("kanban.sprint-get", { id: "SP-1" });

    expect(isMcpToolError(result)).toBe(true);
    const sent = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/kanban.sprint-get"));
    expect(sent.length).toBe(0);
  });

  it("re-resolves workspace on the next call after invalidateWorkspace()", async () => {
    let activeRoot = "/repo/alpha";
    const fetchSpy = mockResolveByPath({
      "/repo/alpha": "WS-ALPHA",
      "/repo/beta": "WS-BETA",
    });
    const client = new CoreClient("http://fake:8080");
    client.setRootsProvider(async () => [activeRoot]);

    await client.callTool("kanban.sprint-get", { id: "SP-1" });
    activeRoot = "/repo/beta";
    client.invalidateWorkspace();
    await client.callTool("kanban.sprint-get", { id: "SP-2" });

    const toolCalls = fetchSpy.mock.calls.filter((c) => (c[0] as string).endsWith("/tools/kanban.sprint-get"));
    expect(wsHeader(toolCalls[0]!)).toBe("WS-ALPHA");
    expect(wsHeader(toolCalls[1]!)).toBe("WS-BETA");
  });
});
