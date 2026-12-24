#!/usr/bin/env node
// Bench of the tool output profiles (CD-UKAR-RECEIPT-REFERENCE-CONTRACT, criterion 12b).
// Runs three fixed tasks through the real MCP proxy (ukar-mcp/dist) once with legacy and once with lean.
// Needs a running core. Usage: node scripts/bench-tool-profiles.mjs [--with-writes] [--out file.json]
// --with-writes adds a temporary card and edits of a temporary file; both are removed at the end.
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const SDK = join(ROOT, "ukar-mcp/node_modules/@modelcontextprotocol/sdk/dist/esm/client");
const { Client } = await import(join(SDK, "index.js"));
const { StdioClientTransport } = await import(join(SDK, "stdio.js"));

const WS = process.env.BENCH_WORKSPACE || "UKAR";
const args = process.argv.slice(2);
const withWrites = args.includes("--with-writes");
const outFile = args.includes("--out") ? args[args.indexOf("--out") + 1] : "";
const NO_RANGE_FILE = "internal/infra/fsconfine/read.go";

/** Tokens as the contract defines them: characters of the serialized result divided by 4. */
const tokensOf = (text) => Math.ceil(text.length / 4);
const textOf = (res) => (res.content ?? []).map((c) => (c.type === "text" ? c.text : "")).join("");
const parse = (t) => { try { return JSON.parse(t); } catch { return null; } };

const ENTRIES = { kanban: "index-kanban.js", code: "index-code.js", data: "index-data.js" };

async function startServers(profile, home) {
  const servers = {};
  for (const [name, entry] of Object.entries(ENTRIES)) {
    const transport = new StdioClientTransport({
      command: "node",
      args: [join(ROOT, "ukar-mcp/dist", entry)],
      env: {
        HOME: process.env.HOME, PATH: process.env.PATH,
        UKAR_TOOL_PROFILE: profile, UKAR_WORKSPACE_ID: WS,
        UKAR_POLICY_HOME: home, UKAR_EPOCH_DIR: join(home, "epoch"),
        CLAUDE_CODE_SESSION_ID: `bench-${profile}-${Date.now()}`,
      },
    });
    const client = new Client({ name: `bench-${profile}`, version: "1.0.0" });
    await client.connect(transport);
    servers[name] = client;
  }
  return servers;
}

/** One task run: counts calls and result tokens; follows a lean cut so both profiles read the same data. */
class Run {
  constructor(servers) { this.servers = servers; this.calls = 0; this.tokens = 0; this.errors = 0; this.steps = []; }
  async call(server, tool, a) {
    this.calls += 1;
    let text = "", isError = false;
    try {
      const res = await this.servers[server].callTool({ name: tool, arguments: a });
      text = textOf(res); isError = res.isError === true;
    } catch (err) { text = String(err.message ?? err); isError = true; }
    const tk = tokensOf(text);
    this.tokens += tk; if (isError) this.errors += 1;
    this.steps.push({ tool, tokens: tk, error: isError });
    return { text, json: parse(text), isError };
  }
  /** Reads a line range, as an agent does after a search: offset and limit are explicit in both profiles. */
  async readRange(path, offset, limit) {
    return this.call("code", "file.read", { path, offset, limit });
  }
}

const P = (rel) => join(ROOT, rel);

async function taskGroom(run, tag) {
  const id = `CD-BENCH-TMP-${tag}`;
  const desc = "Bench card. ".repeat(80);
  await run.call("kanban", "kanban.card-create", { id, workspace_id: WS, title: "Bench temporary card", description: desc, priority: "low", criteria: ["First criterion", "Second criterion"] });
  await run.call("kanban", "kanban.card-get", { id, workspace_id: WS });
  await run.call("kanban", "kanban.card-criteria-add", { id, description: "Third criterion with a measurable result", workspace_id: WS });
  await run.call("kanban", "kanban.card-update", { id, description: desc + " More scope.", workspace_id: WS });
  await run.call("kanban", "kanban.card-get", { id, workspace_id: WS });
  await run.call("kanban", "cardtask.decompose", {
    card_id: id, workspace_id: WS,
    units: [
      { type: "class", name: "bench.One", preconditions: ["a"], postconditions: ["b"], allowed_tools: ["mcp__ukar-code__file_read"] },
      { type: "class", name: "bench.Two", preconditions: ["a"], postconditions: ["b"], allowed_tools: ["mcp__ukar-code__file_read"] },
    ],
  });
  await run.call("kanban", "cardtask.list", { card_id: id });
  await run.call("kanban", "cardtask.get", { id: `${id}-T01` });
  await run.call("kanban", "cardtask.update", { id: `${id}-T01`, validation_report: "bench report" });
  await run.call("kanban", "kanban.card-get", { id, workspace_id: WS });
  await run.call("kanban", "kanban.card-delete", { id, workspace_id: WS });
}

async function taskFixBug(run, dir) {
  const target = join(dir, "target.go");
  const lines = ["package bench", ""];
  for (let i = 1; i <= 150; i += 1) lines.push(`// Item${i} returns ${i}.`, `func Item${i}() int { return ${i} }`, "");
  writeFileSync(target, lines.join("\n"));
  await run.call("code", "domainmap.rag-search", { workspace_id: WS, query: "confined file reader size cap regular file", k: 10 });
  await run.call("code", "file.search", { path: P("internal/infra/fsconfine/read.go"), pattern: "func ", context_lines: 2 });
  await run.readRange(P("internal/infra/fsconfine/read.go"), 20, 60);
  await run.readRange(target, 35, 40);
  if (withWrites) {
    await run.call("code", "file.edit-lines", { path: target, start_line: 40, end_line: 42, new_content: "// Fixed item.\nfunc Fixed() int { return 0 }\n" });
    await run.readRange(target, 35, 40);
    await run.call("code", "file.edit-lines", { path: target, start_line: 60, end_line: 61, new_content: "func Fixed2() int { return 2 }" });
    await run.call("code", "file.search", { path: target, pattern: "Fixed", context_lines: 1 });
    await run.readRange(target, 55, 40);
  }
}

async function taskSearchRead(run) {
  await run.call("code", "file.search", { path: P("internal/app/ref/file_oracle_resolvers.go"), pattern: "Resolver", context_lines: 3 });
  await run.call("code", "domainmap.rag-search", { workspace_id: WS, query: "reference resolver kinds registry", k: 10 });
  await run.call("data", "rag.oracle-search", { query: "how to read the rest of a cut result", top_k: 5 });
  const files = [P("internal/infra/httpapi/ref_read.go"), P("internal/infra/fsconfine/read.go"), P("internal/app/ref/file_oracle_resolvers.go")];
  for (const f of files) await run.readRange(f, 1, 100);
  await run.readRange(files[0], 1, 100);
}

async function runProfile(profile) {
  const home = mkdtempSync(join(tmpdir(), `ukar-bench-${profile}-`));
  const tmpDir = join(ROOT, ".ukar", "bench-tmp", `${profile}-${Date.now()}`);
  mkdirSync(tmpDir, { recursive: true });
  const servers = await startServers(profile, home);
  const out = {};
  try {
    const tag = `${profile.toUpperCase()}-${Date.now().toString(36).toUpperCase()}`;
    const tasks = [["groom", (r) => taskGroom(r, tag), withWrites], ["fixbug", (r) => taskFixBug(r, tmpDir), true], ["searchread", (r) => taskSearchRead(r), true]];
    for (const [name, fn, enabled] of tasks) {
      if (!enabled) continue;
      const run = new Run(servers);
      await fn(run);
      out[name] = { calls: run.calls, tokens: run.tokens, errors: run.errors, steps: run.steps };
    }
    const probe = new Run(servers);
    await probe.call("code", "file.read", { path: P(NO_RANGE_FILE) });
    out.__noRange = { calls: 1, tokens: probe.tokens, errors: probe.errors, steps: probe.steps };
  } finally {
    for (const c of Object.values(servers)) await c.close().catch(() => {});
    rmSync(tmpDir, { recursive: true, force: true });
    rmSync(home, { recursive: true, force: true });
  }
  return out;
}

const legacy = await runProfile("legacy");
const lean = await runProfile("lean");

const pct = (a, b) => (a === 0 ? 0 : Math.round(((a - b) / a) * 1000) / 10);
const report = { when: new Date().toISOString(), withWrites, tasks: {}, verdict: {} };
let allPass = true;
report.info = { noRangeRead: { legacyTokens: legacy.__noRange.tokens, leanTokens: lean.__noRange.tokens, note: "file.read of a source file with no range: legacy returns an outline, lean returns the first lines" } };
for (const name of Object.keys(legacy).filter((k) => !k.startsWith("__"))) {
  const l = legacy[name], n = lean[name];
  const saving = pct(l.tokens, n.tokens);
  const moreCalls = l.calls === 0 ? 0 : Math.round(((n.calls - l.calls) / l.calls) * 1000) / 10;
  const sameSuccess = l.errors === n.errors;
  const pass = saving >= 40 && moreCalls <= 20 && sameSuccess;
  allPass = allPass && pass;
  report.tasks[name] = { legacy: { calls: l.calls, tokens: l.tokens, errors: l.errors }, lean: { calls: n.calls, tokens: n.tokens, errors: n.errors }, tokenSavingPct: saving, extraCallsPct: moreCalls, sameErrorCount: sameSuccess, pass };
}
report.verdict = { allPass, note: "Compactions are not measured by this script. Task success is compared by error count only." };

for (const [name, t] of Object.entries(report.tasks)) {
  console.log(`${name}: legacy ${t.legacy.tokens} tokens in ${t.legacy.calls} calls | lean ${t.lean.tokens} tokens in ${t.lean.calls} calls | saving ${t.tokenSavingPct}% | extra calls ${t.extraCallsPct}% | errors ${t.legacy.errors}/${t.lean.errors} | ${t.pass ? "PASS" : "FAIL"}`);
}
console.log(`info: read of a source file with no range: legacy ${report.info.noRangeRead.legacyTokens} tokens, lean ${report.info.noRangeRead.leanTokens} tokens`);
console.log(`verdict: ${allPass ? "PASS" : "FAIL"} (${report.verdict.note})`);
if (outFile) writeFileSync(outFile, JSON.stringify({ ...report, detail: { legacy, lean } }, null, 2));
process.exit(allPass ? 0 : 1);
