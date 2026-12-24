/**
 * In-process e2e smoke test.
 *
 * Architecture:
 *   SDK Client ↔ InMemoryTransport pair ↔ McpServer (ukar-mcp)
 *                                               ↓ HTTP
 *                                        node:http stub (fake ukar-core)
 *
 * No Postgres, no Ollama, no real ukar-core binary needed.
 */

import * as http from "node:http";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { CoreClient } from "./coreClient.js";
import { PROFILE_TOOL_COUNTS } from "./profiles.js";
import { createServer } from "./server.js";

// ---------------------------------------------------------------------------
// HTTP stub — minimal ukar-core stand-in
// ---------------------------------------------------------------------------

let stubServer: http.Server;
let stubUrl: string;

/** Collects the last request body seen, for assertions. */
let lastRequestBody: unknown = null;

beforeAll(
  () =>
    new Promise<void>((resolve) => {
      stubServer = http.createServer((req, res) => {
        let body = "";
        req.on("data", (chunk: Buffer) => {
          body += chunk.toString();
        });
        req.on("end", () => {
          // Parse and record for test assertions.
          try {
            lastRequestBody = JSON.parse(body);
          } catch {
            lastRequestBody = body;
          }

          const url = req.url ?? "";

          // Health check
          if (req.method === "GET" && url === "/health") {
            res.writeHead(200, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ status: "ok", version: "stub" }));
            return;
          }
          // The start folder resolves to a workspace (the fail-closed guard needs one).
          if (req.method === "POST" && url === "/tools/workspace.resolve-path") {
            res.writeHead(200, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ workspace: { ID: "WS-E2E" } }));
            return;
          }

          // 404 test route — any POST to /tools/domainmap.where-is
          // 404 test route — any POST to /tools/domainmap.where-is
          if (req.method === "POST" && url === "/tools/domainmap.where-is") {
            res.writeHead(404, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ error: "not found" }));
            return;
          }

          // Generic echo — any other POST to /tools/*
          if (req.method === "POST" && url.startsWith("/tools/")) {
            res.writeHead(200, { "Content-Type": "application/json" });
            res.end(JSON.stringify({ echo: lastRequestBody, route: url }));
            return;
          }

          res.writeHead(404);
          res.end();
        });
      });

      stubServer.listen(0, "127.0.0.1", () => {
        const addr = stubServer.address() as { port: number };
        stubUrl = `http://127.0.0.1:${addr.port.toString()}`;
        resolve();
      });
    }),
);

afterAll(
  () =>
    new Promise<void>((resolve) => {
      stubServer.close(() => resolve());
    }),
);

// ---------------------------------------------------------------------------
// MCP client + server setup (InMemoryTransport)
// ---------------------------------------------------------------------------

async function buildConnectedPair(): Promise<{
  mcpClient: Client;
  cleanup: () => Promise<void>;
}> {
  const coreClient = new CoreClient(stubUrl);
  const mcpServer = createServer(coreClient);

  const [serverTransport, clientTransport] =
    InMemoryTransport.createLinkedPair();

  // Connect server to its transport
  await mcpServer.connect(serverTransport);

  // Connect SDK client to its transport
  const mcpClient = new Client({ name: "test-client", version: "0.0.0" });
  await mcpClient.connect(clientTransport);

  return {
    mcpClient,
    cleanup: async () => {
      await mcpClient.close();
    },
  };
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

describe("e2e — tool count", () => {
  it("listTools returns every tool of the 'all' profile", async () => {
    const { mcpClient, cleanup } = await buildConnectedPair();
    try {
      const { tools } = await mcpClient.listTools();
      // Default server is the "all" profile (domainmap + rag + iac + deploy).
      expect(tools).toHaveLength(PROFILE_TOOL_COUNTS.all);
    } finally {
      await cleanup();
    }
  });

  it("tool names include domain-map and RAG tools", async () => {
    const { mcpClient, cleanup } = await buildConnectedPair();
    try {
      const { tools } = await mcpClient.listTools();
      const names = tools.map((t) => t.name);
      expect(names).toContain("domainmap.context-brief");
      expect(names).toContain("domainmap.analyze");
      expect(names).toContain("domainmap.reset");
      expect(names).toContain("rag.index");
      expect(names).toContain("rag.search");
    } finally {
      await cleanup();
    }
  });
});

describe("e2e — forward to stub", () => {
  it("callTool forwards to ukar-core stub and returns its payload", async () => {
    const { mcpClient, cleanup } = await buildConnectedPair();
    try {
      const result = await mcpClient.callTool({
        name: "domainmap.context-brief",
        arguments: { workspace_id: "ws-e2e" },
      });

      expect((result as CallToolResult).isError).toBeFalsy();
      // The stub echoes the body; the MCP server wraps it as JSON text.
      const text = ((result as CallToolResult).content[0] as { type: string; text: string }).text;
      const parsed = JSON.parse(text) as { echo: { workspace_id: string }; route: string };
      expect(parsed.echo).toMatchObject({ workspace_id: "ws-e2e" });
      expect(parsed.route).toBe("/tools/domainmap.context-brief");
    } finally {
      await cleanup();
    }
  });

  it("callTool for rag.search forwards to stub", async () => {
    const { mcpClient, cleanup } = await buildConnectedPair();
    try {
      const result = await mcpClient.callTool({
        name: "rag.search",
        arguments: { query: "handler patterns", k: 3 },
      });

      expect((result as CallToolResult).isError).toBeFalsy();
      const text = ((result as CallToolResult).content[0] as { type: string; text: string }).text;
      const parsed = JSON.parse(text) as { echo: { query: string }; route: string };
      expect(parsed.route).toBe("/tools/rag.search");
      expect(parsed.echo).toMatchObject({ query: "handler patterns", k: 3 });
    } finally {
      await cleanup();
    }
  });
});

describe("e2e — error mapping", () => {
  it("404 from ukar-core propagates as isError in callTool result", async () => {
    const { mcpClient, cleanup } = await buildConnectedPair();
    try {
      const result = await mcpClient.callTool({
        name: "domainmap.where-is",
        arguments: { workspace_id: "ws", fqn: "missing.FQN" },
      });

      expect((result as CallToolResult).isError).toBe(true);
      const text = ((result as CallToolResult).content[0] as { type: string; text: string }).text;
      expect(text).toMatch(/404|not found/i);
    } finally {
      await cleanup();
    }
  });
});
