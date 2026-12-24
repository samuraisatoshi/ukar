import { afterEach, describe, expect, it, vi } from "vitest";
import {
  CoreClient,
  CoreError,
  DEFAULT_CORE_URL,
  resolveCoreURL,
} from "./coreClient";

function mockFetch(impl: typeof fetch): void {
  vi.stubGlobal("fetch", impl as unknown as typeof fetch);
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("resolveCoreURL", () => {
  it("defaults when UKAR_CORE_URL is unset", () => {
    expect(resolveCoreURL(undefined)).toBe(DEFAULT_CORE_URL);
  });

  it("trims trailing slashes from a valid URL", () => {
    expect(resolveCoreURL("http://core:9000/")).toBe("http://core:9000");
  });

  it("fails fast on an empty value (no silent fake fallback)", () => {
    expect(() => resolveCoreURL("   ")).toThrow(/empty/);
  });

  it("fails fast on a non-URL value", () => {
    expect(() => resolveCoreURL("not a url")).toThrow(/not a valid URL/);
  });

  it("rejects non-http(s) schemes", () => {
    expect(() => resolveCoreURL("ftp://core")).toThrow(/http/);
  });
});

describe("CoreClient.callTool", () => {
  it("decodes JSON on a 2xx response", async () => {
    mockFetch((async () =>
      new Response(JSON.stringify({ Workspace: "ws", Columns: [] }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      })) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    const out = await client.callTool<{ Workspace: string }>("kanban.board-view", {
      include_done: false,
    });
    expect(out.Workspace).toBe("ws");
  });

  it("throws CoreError carrying the status on a non-2xx response", async () => {
    mockFetch((async () =>
      new Response(JSON.stringify({ error: "card not found" }), {
        status: 404,
      })) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    await expect(client.callTool("kanban.card-get", { id: "CD-999" })).rejects.toMatchObject({
      name: "CoreError",
      status: 404,
      message: "card not found",
    });
  });

  it("throws CoreError(0) on a transport failure", async () => {
    mockFetch((async () => {
      throw new Error("ECONNREFUSED");
    }) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    const err = await client.callTool("kanban.board-view").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(CoreError);
    expect((err as CoreError).status).toBe(0);
  });

  it("does not leak the request body or secrets into error messages", async () => {
    mockFetch((async () =>
      new Response("", { status: 500 })) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    const err = await client
      .callTool("kanban.card-create", { token: "super-secret-PAT" })
      .catch((e: unknown) => e);
    expect((err as CoreError).message).not.toContain("super-secret-PAT");
  });
});
