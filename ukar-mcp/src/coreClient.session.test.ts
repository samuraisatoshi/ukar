/**
 * Which session id a tool call carries to the core (CD-A2A-OPENCODE-SESSION-IDENTITY).
 *
 * An OpenCode V2 proxy is shared by every conversation of a project, so its
 * calls are attributed from the call's own metadata. Every other caller keeps
 * the coordination files. fetch is stubbed; the session files are real temp files.
 */

import { describe, it, expect, vi, afterEach } from "vitest";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CoreClient } from "./coreClient.js";
import { runWithCaller, type CallerContext } from "./callerContext.js";

const SESSION_HEADER = "X-Ukar-Session-ID";

/** Stubs fetch and returns the headers of every POST to the tool under test. */
function captureToolHeaders(): () => Array<Record<string, string>> {
  const fetchMock = vi.fn().mockResolvedValue({
    ok: true,
    status: 200,
    text: () => Promise.resolve("{}"),
    // Also the workspace.resolve-path answer: the start folder resolves (fail-closed guard).
    json: () => Promise.resolve({ workspace: { ID: "WS-T" } }),
  });
  vi.stubGlobal("fetch", fetchMock);
  return () =>
    fetchMock.mock.calls
      .filter(([url]) => String(url).endsWith("/tools/some.tool"))
      .map(([, init]) => (init as { headers: Record<string, string> }).headers);
}

/** Writes one session file per entry and returns the paths in the same order. */
function sessionFiles(contents: Array<string | null>): string[] {
  const dir = mkdtempSync(join(tmpdir(), "ukar-session-files-"));
  return contents.map((text, i) => {
    const path = join(dir, `file-${i}`);
    if (text !== null) writeFileSync(path, `${text}\n`);
    return path;
  });
}

const openCode = (conversationId?: string): CallerContext => ({ openCodeHost: true, conversationId });

describe("session id of a tool call: OpenCode V2 conversation", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("carries opencode-<conversation id> from the call's metadata, even when session files exist", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles(["claude-by-cc", "claude-ppid", "claude-legacy"]));
    await runWithCaller(openCode("ses_1"), () => client.callTool("some.tool", {}));
    expect(headers()[0][SESSION_HEADER]).toBe("opencode-ses_1");
  });

  it("keeps two concurrent conversations of one proxy apart", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles([null, null, null]));
    await Promise.all([
      runWithCaller(openCode("ses_a"), () => client.callTool("some.tool", {})),
      runWithCaller(openCode("ses_b"), () => client.callTool("some.tool", {})),
      runWithCaller(openCode("ses_a"), () => client.callTool("some.tool", {})),
    ]);
    expect(headers().map((h) => h[SESSION_HEADER]).sort()).toEqual(["opencode-ses_a", "opencode-ses_a", "opencode-ses_b"]);
  });

  it("sends no session header when an OpenCode host gives no conversation id, never a file's id", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles(["claude-by-cc", "claude-ppid", "claude-legacy"]));
    await runWithCaller(openCode(undefined), () => client.callTool("some.tool", {}));
    expect(headers()[0]).not.toHaveProperty(SESSION_HEADER);
  });

  it("sends no session header for an OpenCode host with no conversation id and no files at all", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles([null, null, null]));
    await runWithCaller(openCode(undefined), () => client.callTool("some.tool", {}));
    expect(headers()[0]).not.toHaveProperty(SESSION_HEADER);
  });

  it("uses the conversation id whenever the host sends it, whatever the host calls itself", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles(["claude-by-cc"]));
    await runWithCaller({ openCodeHost: false, conversationId: "ses_named" }, () => client.callTool("some.tool", {}));
    expect(headers()[0][SESSION_HEADER]).toBe("opencode-ses_named");
  });
});

describe("session id of a tool call: every other caller keeps the coordination files", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("outside any caller context the by-CC file wins, then the per-ppid file, then the legacy file", async () => {
    const headers = captureToolHeaders();
    const all = sessionFiles(["by-cc-id", "ppid-id", "legacy-id"]);
    await new CoreClient("http://fake", all).callTool("some.tool", {});
    await new CoreClient("http://fake", all.slice(1)).callTool("some.tool", {});
    await new CoreClient("http://fake", all.slice(2)).callTool("some.tool", {});
    expect(headers().map((h) => h[SESSION_HEADER])).toEqual(["by-cc-id", "ppid-id", "legacy-id"]);
  });

  it("skips an absent file, an empty path and a blank file, and sends nothing when none has an id", async () => {
    const headers = captureToolHeaders();
    const files = sessionFiles([null, "   ", null]);
    await new CoreClient("http://fake", ["", ...files]).callTool("some.tool", {});
    expect(headers()[0]).not.toHaveProperty(SESSION_HEADER);
  });

  it("a caller context of another host without a conversation id behaves as no context at all", async () => {
    const headers = captureToolHeaders();
    const client = new CoreClient("http://fake", sessionFiles(["by-cc-id"]));
    await runWithCaller({ openCodeHost: false }, () => client.callTool("some.tool", {}));
    expect(headers()[0][SESSION_HEADER]).toBe("by-cc-id");
  });
});
