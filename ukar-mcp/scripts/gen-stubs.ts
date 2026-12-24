/**
 * EP-071 W1 — typed TS stub catalog generator CLI (pilot: ukar-kanban).
 *
 * Source of truth: the JSON Schema the MCP SDK already emits for each tool via
 * `tools/list` (converted from the Zod shape registered in src/tools/*). We
 * build an in-process server/client pair (same harness as e2e.test.ts), list
 * the tools, and emit one typed stub file per tool under stubs/<server>/.
 *
 * Pure rendering lives in ./stubgen.ts (unit-tested); this file is only IO +
 * the MCP harness. No third-party dependency is added.
 *
 * Run:   tsx scripts/gen-stubs.ts [profile]      (default profile: kanban)
 * Output: stubs/<server-name>/<sanitized-tool>.ts  +  index.ts  +  _baseline.json
 */

import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { InMemoryTransport } from "@modelcontextprotocol/sdk/inMemory.js";
import { CoreClient } from "../src/coreClient.js";
import { createServer } from "../src/server.js";
import { isProfile, type Profile, SERVER_NAMES } from "../src/profiles.js";
import { type JsonSchema, sanitizeFile, stubSource } from "./stubgen.js";

async function main(): Promise<void> {
  const profileArg = process.argv[2] ?? "kanban";
  if (!isProfile(profileArg)) {
    throw new Error(
      `unknown profile "${profileArg}" — expected one of code|infra|data|all|kanban|workspace|system|security`,
    );
  }
  const profile: Profile = profileArg;
  const serverName = SERVER_NAMES[profile];

  // listTools is a local registration read; the dummy URL is never contacted.
  const coreClient = new CoreClient("http://127.0.0.1:1");
  const mcpServer = createServer(coreClient, profile);
  const [serverTransport, clientTransport] = InMemoryTransport.createLinkedPair();
  await mcpServer.connect(serverTransport);
  const mcpClient = new Client({ name: "stub-generator", version: "0.0.0" });
  await mcpClient.connect(clientTransport);

  const { tools } = await mcpClient.listTools();

  const here = dirname(fileURLToPath(import.meta.url));
  const outDir = join(here, "..", "stubs", serverName);
  rmSync(outDir, { recursive: true, force: true });
  mkdirSync(outDir, { recursive: true });

  const baseline: { tool: string; file: string; stub_bytes: number; schema_bytes: number }[] = [];
  const indexLines: string[] = [
    "// AUTO-GENERATED — EP-071 W1 stub catalog index. Do not edit by hand.",
    `// Server: ${serverName}  Tools: ${tools.length.toString()}`,
    "",
  ];

  const sorted = [...tools].sort((a, b) => a.name.localeCompare(b.name));
  for (const tool of sorted) {
    const schema = (tool.inputSchema ?? { type: "object" }) as JsonSchema;
    const src = stubSource(serverName, tool.name, tool.description ?? "", schema);
    const file = `${sanitizeFile(tool.name)}.ts`;
    writeFileSync(join(outDir, file), src);
    indexLines.push(`export * as ${sanitizeFile(tool.name)} from "./${file.replace(/\.ts$/, ".js")}";`);
    baseline.push({
      tool: tool.name,
      file,
      stub_bytes: Buffer.byteLength(src, "utf8"),
      schema_bytes: Buffer.byteLength(JSON.stringify(schema), "utf8"),
    });
  }
  writeFileSync(join(outDir, "index.ts"), indexLines.join("\n") + "\n");
  writeFileSync(
    join(outDir, "_baseline.json"),
    JSON.stringify({ server: serverName, count: tools.length, tools: baseline }, null, 2) + "\n",
  );

  await mcpClient.close();

  const totalStub = baseline.reduce((s, b) => s + b.stub_bytes, 0);
  const totalSchema = baseline.reduce((s, b) => s + b.schema_bytes, 0);
  process.stdout.write(
    `generated ${tools.length.toString()} stubs for ${serverName} -> ${outDir}\n` +
      `total stub bytes: ${totalStub.toString()} | total raw-schema bytes: ${totalSchema.toString()}\n`,
  );
}

main().catch((err: unknown) => {
  process.stderr.write(`gen-stubs failed: ${String(err)}\n`);
  process.exit(1);
});
