#!/usr/bin/env node
// Reads ~/.ukar/telemetry/tool-output-*.jsonl (no content inside) and prints top tools by tokens,
// dedupe hits, truncations and every result above its class budget (ukar-mcp/tool-budgets.json).

import { existsSync, readdirSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");

function args() {
  const out = { dir: "", days: 0, budgets: join(ROOT, "ukar-mcp", "tool-budgets.json"), top: 20 };
  const a = process.argv.slice(2);
  for (let i = 0; i < a.length; i++) {
    const v = a[i + 1];
    if (a[i] === "--dir") [out.dir, i] = [v, i + 1];
    else if (a[i] === "--days") [out.days, i] = [Number(v), i + 1];
    else if (a[i] === "--budgets") [out.budgets, i] = [v, i + 1];
    else if (a[i] === "--top") [out.top, i] = [Number(v), i + 1];
    else throw new Error(`unknown argument "${a[i]}" (use --dir --days --budgets --top)`);
  }
  if (!out.dir) out.dir = join((process.env.UKAR_POLICY_HOME ?? "").trim() || join(homedir(), ".ukar"), "telemetry");
  return out;
}

function loadBudgets(path) {
  if (!existsSync(path)) throw new Error(`budget manifest not found: ${path}`);
  const m = JSON.parse(readFileSync(path, "utf8"));
  // Raw tools are never cut, so they have no visible budget (Infinity).
  return (rec) => {
    if (rec.error) return m.error_tokens;
    if (m.classes[rec.class]?.uncapped === true) return Infinity;
    return m.tools[rec.tool]?.tokens ?? m.classes[rec.class]?.tokens ?? m.total_tokens;
  };
}

function readRecords(dir, days) {
  if (!existsSync(dir)) throw new Error(`telemetry dir not found: ${dir}`);
  let files = readdirSync(dir).filter((f) => /^tool-output-\d{8}\.jsonl$/.test(f)).sort();
  if (days > 0) files = files.slice(-days);
  const recs = [];
  let bad = 0;
  for (const f of files) {
    for (const line of readFileSync(join(dir, f), "utf8").split("\n")) {
      if (!line.trim()) continue;
      try {
        recs.push(JSON.parse(line));
      } catch {
        bad++;
      }
    }
  }
  return { recs, files, bad };
}

function main() {
  const opt = args();
  const budgetOf = loadBudgets(opt.budgets);
  const { recs, files, bad } = readRecords(opt.dir, opt.days);
  const by = new Map();
  const over = [];
  for (const r of recs) {
    const t = by.get(r.tool) ?? { tool: r.tool, cls: r.class, calls: 0, tokens: 0, deduped: 0, truncated: 0, errors: 0, over: 0 };
    t.calls++;
    t.tokens += r.tokens;
    t.deduped += r.deduped ? 1 : 0;
    t.truncated += r.truncated ? 1 : 0;
    t.errors += r.error ? 1 : 0;
    const budget = budgetOf(r);
    if (r.tokens > budget && r.profile === "lean") {
      t.over++;
      over.push({ ...r, budget });
    }
    by.set(r.tool, t);
  }
  const rows = [...by.values()].sort((a, b) => b.tokens - a.tokens);
  const profiles = {};
  for (const r of recs) profiles[r.profile] = (profiles[r.profile] ?? 0) + r.tokens;
  console.log(`files=${files.length} calls=${recs.length} unreadable_lines=${bad} tokens_by_profile=${JSON.stringify(profiles)}`);
  console.log(`\nTOP ${opt.top} TOOLS BY TOKENS`);
  console.log(`${"tool".padEnd(34)} ${"class".padEnd(8)} ${"calls".padStart(6)} ${"tokens".padStart(9)} ${"dedup".padStart(6)} ${"trunc".padStart(6)} ${"err".padStart(5)} ${"over".padStart(5)}`);
  for (const t of rows.slice(0, opt.top)) {
    console.log(`${t.tool.padEnd(34)} ${String(t.cls).padEnd(8)} ${String(t.calls).padStart(6)} ${String(t.tokens).padStart(9)} ${String(t.deduped).padStart(6)} ${String(t.truncated).padStart(6)} ${String(t.errors).padStart(5)} ${String(t.over).padStart(5)}`);
  }
  const sum = (k) => rows.reduce((s, t) => s + t[k], 0);
  const refFailed = recs.filter((r) => r.ref_failed === true).length;
  console.log(`\nDEDUPE HITS ${sum("deduped")}  TRUNCATIONS ${sum("truncated")}  REF_PUT_FAILED ${refFailed}  ERRORS ${sum("errors")}`);
  console.log(`\nABOVE CLASS BUDGET (lean only): ${over.length}`);
  for (const r of over.sort((a, b) => b.tokens - a.tokens)) {
    console.log(`${r.ts} ${r.tool} class=${r.class} tokens=${r.tokens} budget=${r.budget} session=${String(r.session).slice(0, 12)}`);
  }
}

try {
  main();
} catch (err) {
  process.stderr.write(`tool-output-report: ${err instanceof Error ? err.message : String(err)}\n`);
  process.exit(1);
}
