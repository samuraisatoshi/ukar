import { afterEach, describe, expect, it, vi } from "vitest";
import { CoreClient, CoreError } from "./coreClient";

function mockFetch(impl: typeof fetch): void {
  vi.stubGlobal("fetch", impl as unknown as typeof fetch);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("CD-086 coreClient error sanitisation", () => {
  it("does not relay a raw non-JSON upstream body to the caller", async () => {
    mockFetch((async () =>
      new Response("Traceback: open /srv/secret/path failed at line 42", {
        status: 500,
      })) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    const err = await client.callTool("kanban.board-view").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(CoreError);
    const msg = (err as CoreError).message;
    expect(msg).toBe("ukar-core request failed");
    expect(msg).not.toContain("/srv/secret");
  });

  it("trusts and caps the structured JSON .error message", async () => {
    const long = "x".repeat(500);
    mockFetch((async () =>
      new Response(JSON.stringify({ error: long }), { status: 422 })) as typeof fetch);

    const client = new CoreClient("http://core:8080");
    const err = await client.callTool("kanban.card-get", { id: "X" }).catch((e: unknown) => e);
    const msg = (err as CoreError).message;
    expect(msg.length).toBeLessThanOrEqual(200);
    expect(long.startsWith(msg)).toBe(true);
  });
});
