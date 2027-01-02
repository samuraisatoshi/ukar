import { spawn, type ChildProcess } from "node:child_process";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

const here = fileURLToPath(new URL(".", import.meta.url));
const repoRoot = resolve(here, "..", "..");
const SCOPED_KEY = "ukar_live_e2e_scoped";

function startHarness(): Promise<{ proc: ChildProcess; baseUrl: string }> {
  return new Promise((resolveReady, rejectReady) => {
    const proc = spawn("go", ["run", "-mod=mod", "./scripts/mcphttp-e2e-harness"], {
      cwd: repoRoot,
      stdio: ["ignore", "pipe", "pipe"],
    });
    let buf = "";
    let stderr = "";
    const timer = setTimeout(() => {
      proc.kill("SIGTERM");
      rejectReady(new Error(`harness timed out; stderr=${stderr}`));
    }, 30_000);

    proc.stdout.on("data", (chunk: Buffer) => {
      buf += chunk.toString("utf8");
      const line = buf.split("\n").find((l) => l.startsWith("READY "));
      if (line) {
        clearTimeout(timer);
        resolveReady({ proc, baseUrl: line.slice("READY ".length).trim() });
      }
    });
    proc.stderr.on("data", (chunk: Buffer) => {
      stderr += chunk.toString("utf8");
    });
    proc.on("exit", (code) => {
      clearTimeout(timer);
      if (!buf.includes("READY ")) {
        rejectReady(new Error(`harness exited early (${code}): ${stderr}`));
      }
    });
  });
}

async function connectClient(url: string, headers: Record<string, string> = {}) {
  const transport = new StreamableHTTPClientTransport(new URL(url), {
    requestInit: { headers },
  });
  const client = new Client({ name: "ukar-e2e-test", version: "1.0.0" });
  await client.connect(transport);
  return { client, transport };
}

describe("Streamable HTTP MCP end-to-end (CD-MCP-05)", () => {
  let proc: ChildProcess;
  let baseUrl: string;

  beforeAll(async () => {
    const started = await startHarness();
    proc = started.proc;
    baseUrl = started.baseUrl;
  }, 45_000);

  afterAll(async () => {
    if (proc && !proc.killed) {
      proc.kill("SIGTERM");
      await new Promise((r) => proc.once("exit", r));
    }
  });

  it("serves core tools, resources, templates, prompts, and closes session over loopback", async () => {
    const { client, transport } = await connectClient(`${baseUrl}/mcp/core?workspace_id=ukar`);
    try {
      const tools = await client.listTools();
      expect(tools.tools.length).toBe(27);

      const hc = await client.callTool({ name: "healthcheck", arguments: {} });
      const hcText = ((hc.content as Array<{ text?: string }>) ?? [])[0]?.text ?? "";
      expect(hcText).toContain('"status":"ok"');

      const resList = await client.listResources();
      expect(resList.resources.some((r) => r.uri === "ukar://agents")).toBe(true);

      const guide = await client.readResource({ uri: "ukar://agents" });
      expect(((guide.contents[0] as { text?: string })?.text ?? "")).toContain("ASD-STE100");

      const tpls = await client.listResourceTemplates();
      expect(tpls.resourceTemplates.length).toBe(4);

      const prompts = await client.listPrompts();
      expect(prompts.prompts.length).toBe(10);

      const startPrompt = await client.getPrompt({
        name: "ukar-start-card",
        arguments: { card_id: "CD-1", workspace_id: "ukar" },
      });
      const promptText = (startPrompt.messages[0]?.content as { text?: string })?.text ?? "";
      expect(promptText).toContain("Live next-step: intent=review");

      await transport.terminateSession();
    } finally {
      await client.close().catch(() => {});
    }
  });

  it("serves restored all profile with extended hot parameters and caps kanban list output", async () => {
    const allConn = await connectClient(`${baseUrl}/mcp/all?workspace_id=ukar`);
    try {
      const allTools = await allConn.client.listTools();
      expect(allTools.tools.length).toBe(464);
      const names = new Set(allTools.tools.map((t) => t.name));
      for (const n of [
        "config.get",
        "ref.read",
        "doc.summarize",
        "security.surface-check",
        "workspace.resolve-path",
        "azure-pipeline-trigger",
      ]) {
        expect(names.has(n), `missing ${n} in /mcp/all`).toBe(true);
      }
      const fileRead = allTools.tools.find((t) => t.name === "file.read");
      const props = ((fileRead?.inputSchema as { properties?: Record<string, unknown> })?.properties ?? {});
      for (const k of ["full", "fresh", "cursor", "max_chars"]) {
        expect(k in props, `file.read missing hot param ${k}`).toBe(true);
      }
    } finally {
      await allConn.client.close().catch(() => {});
    }

    const kbConn = await connectClient(`${baseUrl}/mcp/kanban?workspace_id=ukar`);
    try {
      const listRes = await kbConn.client.callTool({
        name: "kanban.card-list",
        arguments: { workspace_id: "ukar" },
      });
      const raw = ((listRes.content as Array<{ text?: string }>) ?? [])[0]?.text ?? "";
      const parsed = JSON.parse(raw) as { truncated?: boolean; items_shown?: number; ref?: string };
      expect(parsed.truncated).toBe(true);
      expect(parsed.items_shown).toBe(25);
      expect(parsed.ref).toMatch(/^ref:art:/);
    } finally {
      await kbConn.client.close().catch(() => {});
    }
  });

  it("enforces fail-closed auth and workspace/profile scopes on simulated Tailscale proxy", async () => {
    const proxyHeaders = { "X-Forwarded-For": "100.64.0.14" };

    // Missing auth header on proxied request -> 401.
    const noAuth = await fetch(`${baseUrl}/mcp/core`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...proxyHeaders },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "ping" }),
    });
    expect(noAuth.status).toBe(401);

    // Wrong profile with scoped API key -> 403.
    const badProfile = await fetch(`${baseUrl}/mcp/code`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${SCOPED_KEY}`,
        ...proxyHeaders,
      },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "ping" }),
    });
    expect(badProfile.status).toBe(403);

    // Authorized profile with scoped API key succeeds, but cross-workspace tool call fails closed.
    const scopedConn = await connectClient(`${baseUrl}/mcp/core?workspace_id=ukar`, {
      Authorization: `Bearer ${SCOPED_KEY}`,
      ...proxyHeaders,
    });
    try {
      const okCall = await scopedConn.client.callTool({ name: "healthcheck", arguments: {} });
      expect(okCall.isError).toBeFalsy();

      const deniedWs = await scopedConn.client.callTool({
        name: "kanban.manage",
        arguments: { workspace_id: "other", action: "card-list", payload: {} },
      });
      expect(deniedWs.isError).toBe(true);
    } finally {
      await scopedConn.client.close().catch(() => {});
    }
  });
});
