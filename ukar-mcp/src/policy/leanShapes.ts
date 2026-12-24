// Pure emulation of the core's lean shapes (receipt, brief) over a legacy result.
// Replay and tests only: the proxy never reshapes a result at run time.

import { classify, normalizeToolName, CLASS_BUDGETS } from "./classes.js";
import { isPlainObject } from "./tokens.js";

const NESTED = ["task", "card", "cardtask", "result", "data", "item", "record"];
const ID_KEYS = ["id", "task_id", "cardtask_id", "card_id", "path", "name", "key"];
const STATUS_KEYS = ["status", "new_status", "state", "verdict"];
const COUNT_KEYS = ["n", "count", "lines_delta", "updated", "deleted", "total"];
const REV_KEYS = ["rev", "revision", "hash", "version"];
const TEXT_KEYS = ["match", "text", "line_text", "content", "snippet", "summary", "title"];
const LINE_KEYS = ["line", "line_number", "lineno", "start_line"];

type Obj = Record<string, unknown>;

function short(v: unknown, max: number): unknown {
  if (typeof v !== "string") return v;
  const first = v.split("\n", 1)[0] ?? "";
  return first.length > max ? `${first.slice(0, max - 1)}…` : first;
}

function pick(sources: readonly Obj[], keys: readonly string[]): unknown {
  for (const src of sources) {
    for (const k of keys) {
      const v = src[k];
      if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return v;
    }
  }
  return undefined;
}

/** True when a 2xx body still reports a failure or a block; the shaping keeps it whole. */
export function isErrorLike(value: unknown): boolean {
  if (!isPlainObject(value)) return false;
  if (typeof value.error === "string" && value.error !== "") return true;
  if (value.ok === false || value.success === false || value.blocked === true) return true;
  for (const k of ["errors", "violations"]) {
    const v = value[k];
    if (Array.isArray(v) && v.length > 0) return true;
  }
  return false;
}

/** Receipt {ok,id,status|n,rev,ids} of a mutation result; never echoes the input, keeps every id. */
export function projectReceipt(value: unknown): Obj {
  if (Array.isArray(value)) {
    const ids = createdIds({ rows: value });
    return ids.length > 0 ? { ok: true, n: value.length, ids } : { ok: true, n: value.length };
  }
  if (!isPlainObject(value)) return { ok: true };
  const sources: Obj[] = [value, ...NESTED.map((k) => value[k]).filter(isPlainObject)];
  const out: Obj = { ok: value.ok !== false };
  const id = pick(sources, ID_KEYS);
  if (id !== undefined) out.id = short(id, 64);
  const status = pick(sources, STATUS_KEYS);
  if (status !== undefined) out.status = short(status, 32);
  else {
    const n = pick(sources, COUNT_KEYS);
    if (n !== undefined) out.n = n;
  }
  const rev = pick(sources, REV_KEYS);
  if (rev !== undefined) out.rev = short(rev, 24);
  const warn = pick(sources, ["warning", "warnings", "message"]);
  if (warn !== undefined) out.warn = warn;
  const ids = createdIds(value);
  if (ids.length > 0) out.ids = ids;
  return out;
}

/** Every id inside an array of objects (e.g. the tasks a decompose created): a receipt keeps them. */
function createdIds(value: Obj): string[] {
  const ids: string[] = [];
  for (const v of Object.values(value)) {
    if (!Array.isArray(v)) continue;
    for (const row of v) {
      const id = isPlainObject(row) ? pick([row], ["id", "task_id", "cardtask_id", "card_id"]) : undefined;
      if (id !== undefined) ids.push(String(id));
    }
  }
  return ids;
}

function mainArray(value: unknown): { key: string | null; rows: unknown[] } | undefined {
  if (Array.isArray(value)) return { key: null, rows: value };
  if (!isPlainObject(value)) return undefined;
  let best: { key: string; rows: unknown[] } | undefined;
  for (const [k, v] of Object.entries(value)) {
    if (Array.isArray(v) && (!best || v.length > best.rows.length)) best = { key: k, rows: v };
  }
  return best;
}

/** One short line per hit; refKind turns the hit id into a ref:<kind>:<id>. */
function briefHits(value: unknown, max: number, refKind?: string): Obj {
  const found = mainArray(value);
  if (!found) return isPlainObject(value) ? value : { value };
  const hits = found.rows.slice(0, max).map((row): unknown => {
    if (!isPlainObject(row)) return short(row, 120);
    const hit: Obj = {};
    const src: Obj[] = [row, ...["chunk", "item", "entity", "doc"].map((k) => row[k]).filter(isPlainObject)];
    const id = pick(src, ["id", "entity_id", "chunk_id", "path", "file"]);
    if (id !== undefined) hit[refKind ? "ref" : "id"] = refKind ? `ref:${refKind}:${String(id)}` : id;
    const line = pick(src, LINE_KEYS);
    if (line !== undefined) hit.line = line;
    const text = pick(src, TEXT_KEYS);
    if (text !== undefined) hit.text = short(text, refKind ? 160 : 120);
    if (typeof row.score === "number") hit.score = Math.round(row.score * 1000) / 1000;
    return hit;
  });
  const out: Obj = { n: found.rows.length, hits };
  if (found.rows.length > max) out.cursor = max;
  return out;
}

function briefText(value: unknown, keep: readonly string[]): unknown {
  if (!isPlainObject(value)) return value;
  const lines = CLASS_BUDGETS.read.lines ?? 120;
  const out: Obj = {};
  for (const k of keep) if (value[k] !== undefined) out[k] = value[k];
  if (typeof value.content === "string") {
    const all = value.content.split("\n");
    out.content = all.slice(0, lines).join("\n");
    if (all.length > lines) out.cursor = lines;
  }
  return out;
}

function briefCard(value: unknown): unknown {
  if (!isPlainObject(value)) return value;
  const out: Obj = {};
  for (const k of ["id", "status", "priority", "epic_id", "sprint_id", "rev"]) {
    if (value[k] !== undefined) out[k] = value[k];
  }
  if (value.title !== undefined) out.title = short(value.title, 120);
  const criteria = value.criteria;
  if (Array.isArray(criteria)) {
    const met = criteria.filter((c) => isPlainObject(c) && (c.Met === true || c.met === true)).length;
    out.criteria = `${met}/${criteria.length} met`;
  }
  return out;
}

function briefRows(value: unknown, max: number, keep: readonly string[]): unknown {
  const found = mainArray(value);
  if (!found) return value;
  const rows = found.rows.slice(0, max).map((r) => {
    if (!isPlainObject(r)) return r;
    const o: Obj = {};
    for (const k of keep) if (r[k] !== undefined) o[k] = short(r[k], 80);
    return o;
  });
  const out: Obj = { n: found.rows.length, rows };
  if (found.rows.length > max) out.cursor = max;
  return out;
}

/** The 7 hot tools with a dedicated brief shape (besides receipts for mutations). */
export const HOT_BRIEF_TOOLS: readonly string[] = [
  "file_read", "file_read-section", "file_search", "rag_oracle-search",
  "domainmap_rag-search", "kanban_card-get", "kanban_sprint-list",
];

/** Lean shape the core is expected to return for this tool, emulated from a legacy result. */
export function emulateLean(tool: string, legacy: unknown): unknown {
  const name = normalizeToolName(tool);
  if (isErrorLike(legacy)) return legacy;
  switch (name) {
    case "file_read":
      return briefText(legacy, ["path", "total_lines", "offset", "has_more", "hash"]);
    case "file_read-section":
      return briefText(legacy, ["path", "heading", "hash"]);
    case "file_search":
      return briefHits(legacy, CLASS_BUDGETS.search.rows ?? 10);
    case "rag_oracle-search":
      return briefHits(legacy, CLASS_BUDGETS.search.rows ?? 10, "oracle");
    case "domainmap_rag-search":
      return briefHits(legacy, CLASS_BUDGETS.search.rows ?? 10);
    case "kanban_card-get":
      return briefCard(legacy);
    case "kanban_sprint-list":
      return briefRows(legacy, CLASS_BUDGETS.list.rows ?? 25, ["id", "name", "status", "goal"]);
  }
  return classify(name) === "mutation" ? projectReceipt(legacy) : legacy;
}
