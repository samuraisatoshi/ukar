#!/usr/bin/env node
// UPPER BOUND: replays recorded legacy UKAR results through an EMULATION of what the core returns
// (id-keeping receipts, hot briefs) plus the proxy cut-to-ref and core-confirmed dedupe.

import { createReadStream, existsSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const POLICY_DIR = join(ROOT, "ukar-mcp", "src", "policy");

async function loadPolicy() {
  const require = createRequire(join(ROOT, "ukar-mcp", "package.json"));
  const esbuild = require("esbuild");
  const out = esbuild.buildSync({
    stdin: {
      contents: ["leanShapes", "cap", "classes", "tokens", "toolCall"].map((m) => `export * from "./${m}.ts";`).join("\n"),
      resolveDir: POLICY_DIR, loader: "ts",
    },
    bundle: true, format: "esm", platform: "node", write: false,
  });
  const code = out.outputFiles[0].text;
  return import(`data:text/javascript;base64,${Buffer.from(code).toString("base64")}`);
}

function resultText(content) {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) return content.filter((c) => c && c.type === "text").map((c) => c.text).join("");
  return "";
}

function parse(text) {
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

const STUB_TOKENS = 30;
const VERIFIED_WINDOW = 10;
const READ_CLASSES = new Set(["get", "list", "search", "read"]);

async function main() {
  const path = process.argv[2];
  if (!path || !existsSync(path)) throw new Error(`usage: replay-token-savings.mjs <transcript.jsonl> (got "${path ?? ""}")`);
  const P = await loadPolicy();
  const uses = new Map();
  const rows = new Map();
  const seen = new Map();
  let call = 0;
  let epoch = 0;
  let lastMutation = 0;
  const lines = createInterface({ input: createReadStream(path, "utf8"), crlfDelay: Infinity });
  for await (const line of lines) {
    if (!line.trim()) continue;
    let ev;
    try {
      ev = JSON.parse(line);
    } catch {
      continue;
    }
    if (ev.type === "summary" || ev.isCompactSummary === true) epoch++;
    const content = ev.message && Array.isArray(ev.message.content) ? ev.message.content : [];
    for (const block of content) {
      if (block.type === "tool_use" && typeof block.name === "string" && block.name.startsWith("mcp__ukar-")) {
        uses.set(block.id, { name: block.name, input: block.input ?? {} });
      }
      if (block.type !== "tool_result" || !uses.has(block.tool_use_id)) continue;
      const use = uses.get(block.tool_use_id);
      const tool = P.normalizeToolName(use.name);
      const cls = P.classify(tool);
      const text = resultText(block.content);
      const before = Math.ceil(text.length / 4);
      call++;
      let after = before;
      const ref = `ref:${tool}:0123456789abcdef0123456789abcdef`;
      if (cls === "raw") after = before;
      else if (block.is_error === true) {
        if (P.errorTooLong(text)) after = P.tokensOf([{ type: "text", text: P.capErrorText(text, ref).text }]);
      } else {
        const lean = P.emulateLean(tool, parse(text));
        const input = use.input;
        const capped = P.capResult(lean, {
          cls, ref, hot: P.HOT_PARAM_TOOLS.has(tool), full: input.full === true || input.format === "full",
          maxChars: typeof input.max_chars === "number" ? input.max_chars : undefined,
          limitLines: typeof input.limit === "number" ? input.limit : undefined,
        });
        after = P.tokensOf(capped.value);
      }
      let dedupe = after;
      if (!READ_CLASSES.has(cls)) lastMutation = call;
      else if (block.is_error !== true && P.supportsIfHash(tool)) {
        const key = `${tool}\n${P.canonicalJson(use.input)}`;
        const prev = seen.get(key);
        const gap = prev ? call - prev.call : Infinity;
        // Conservative: any non-read UKAR call since the earlier read counts as "changed".
        if (prev && prev.epoch === epoch && gap < VERIFIED_WINDOW && prev.call > lastMutation) {
          dedupe = Math.min(after, STUB_TOKENS);
        } else seen.set(key, { call, epoch });
      }
      const r = rows.get(tool) ?? { tool, cls, calls: 0, before: 0, after: 0, dedupe: 0 };
      r.calls++;
      r.before += before;
      r.after += after;
      r.dedupe += dedupe;
      rows.set(tool, r);
    }
  }
  report([...rows.values()], new Set(P.HOT_BRIEF_TOOLS));
}

function pct(a, b) {
  return b === 0 ? "0.0%" : `${(((b - a) / b) * 100).toFixed(1)}%`;
}

function report(rows, hot) {
  const sum = (k) => rows.reduce((s, r) => s + r[k], 0);
  const fmt = (r) =>
    `${r.tool.padEnd(34)} ${r.cls.padEnd(8)} ${String(r.calls).padStart(6)} ${String(r.before).padStart(10)} ${String(r.after).padStart(10)} ${String(r.dedupe).padStart(10)} ${pct(r.dedupe, r.before).padStart(7)}`;
  console.log("UPPER BOUND (emulated core shapes). Tokens = chars/4 of the recorded tool_result text.");
  console.log(`${"tool".padEnd(34)} ${"class".padEnd(8)} ${"calls".padStart(6)} ${"before".padStart(10)} ${"shape+cap".padStart(10)} ${"+dedupe".padStart(10)} ${"saved".padStart(7)}`);
  rows.sort((a, b) => b.before - a.before);
  for (const r of rows.slice(0, 25)) console.log(fmt(r));
  const hotRows = rows.filter((r) => hot.has(r.tool) || r.cls === "mutation");
  console.log(`\nhot tools (7 brief) + all mutations: before ${hotRows.reduce((s, r) => s + r.before, 0)} after ${hotRows.reduce((s, r) => s + r.dedupe, 0)}`);
  for (const r of rows.filter((x) => hot.has(x.tool))) console.log(fmt(r));
  console.log(`\nTOTAL UKAR calls=${sum("calls")} before=${sum("before")} shape+cap=${sum("after")} (${pct(sum("after"), sum("before"))}) +dedupe=${sum("dedupe")} (${pct(sum("dedupe"), sum("before"))})`);
}

main().catch((err) => {
  process.stderr.write(`replay-token-savings: ${err instanceof Error ? err.message : String(err)}\n`);
  process.exit(1);
});
