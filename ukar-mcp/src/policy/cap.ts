// Structure-aware cap: rows, then lines, then the heaviest node, then a preview envelope.
// A cut never reshapes data and always carries the ref that holds the full text.

import { CLASS_BUDGETS, ERROR_TOKENS, TOTAL_TOKENS, type ToolClass } from "./classes.js";
import { isErrorLike } from "./leanShapes.js";
import { isPlainObject, serialize, tokensOf } from "./tokens.js";

export interface CapOptions {
  readonly cls: ToolClass;
  /** The ref that holds the full text; every cut carries it. */
  readonly ref: string;
  /** True for the hot tools whose schema really has a cursor. */
  readonly hot?: boolean;
  readonly full?: boolean;
  readonly maxChars?: number;
  readonly limitLines?: number;
}

export interface CapOutcome {
  readonly value: unknown;
  readonly truncated: boolean;
}

type Obj = Record<string, unknown>;

export const REF_HOW = "call ref_read with this ref for the rest";
/** Length-alike ref used to decide whether a cut is needed before the ref exists. */
export const PENDING_REF = "ref:pending:00000000000000000000000000000000";

const MARK_KEYS: ReadonlySet<string> = new Set(["truncated", "total", "ref", "how"]);
const MAX_READ_LINES = 400;
const TOKENS_PER_LINE = 15;

interface Limits {
  tokens: number;
  rows?: number;
  lines?: number;
}

function limitsFor(opts: CapOptions, value: unknown): Limits {
  if (isErrorLike(value)) return { tokens: ERROR_TOKENS };
  // A core receipt is never cut below the total cap; its 60-token budget is checked by telemetry.
  if (opts.cls === "mutation") return { tokens: TOTAL_TOKENS };
  const b = CLASS_BUDGETS[opts.cls];
  if (opts.maxChars !== undefined && opts.maxChars > 0) {
    return { tokens: Math.ceil(opts.maxChars / 4) };
  }
  if (opts.cls === "read" && opts.limitLines !== undefined && opts.limitLines > (b.lines ?? 0)) {
    const lines = Math.min(opts.limitLines, MAX_READ_LINES);
    return { tokens: Math.max(b.tokens, lines * TOKENS_PER_LINE), lines };
  }
  return { tokens: b.tokens, rows: b.rows, lines: b.lines };
}

interface Primary {
  readonly path: readonly string[];
  readonly kind: "rows" | "text";
}

/** True when capResult would cut this value (decided before a ref is stored). */
export function wouldCut(value: unknown, opts: Omit<CapOptions, "ref">): boolean {
  return capResult(value, { ...opts, ref: PENDING_REF }).truncated;
}

/** Cuts a default result to its class budget; full=true and raw tools return it unchanged. */
export function capResult(value: unknown, opts: CapOptions): CapOutcome {
  if (opts.full === true || CLASS_BUDGETS[opts.cls].uncapped === true) return { value, truncated: false };
  const limits = limitsFor(opts, value);
  const total = tokensOf(value);
  let work: unknown = structuredClone(value);
  let primary: Primary | undefined;
  let cut = false;
  const errorLike = isErrorLike(value);
  if (!errorLike) {
    if (limits.rows !== undefined) {
      const kept = cutPrimaryRows(work, limits.rows);
      if (kept !== undefined) [work, primary, cut] = [kept.value, { path: [kept.key], kind: "rows" }, true];
    }
    if (limits.lines !== undefined) {
      const kept = cutLongText(work, limits.lines);
      if (kept !== undefined) {
        [work, cut] = [kept.value, true];
        primary ??= { path: kept.path, kind: "text" };
      }
    }
  }
  if (!cut && total <= limits.tokens) return { value, truncated: false };
  const withCursor = opts.hot === true && !errorLike;
  const how = (root: Obj | undefined): string => {
    const n = withCursor && root && primary ? finalCursor(root, primary) : undefined;
    return n === undefined ? REF_HOW : `${REF_HOW}, or cursor=${n}`;
  };
  return { value: fit(work, limits.tokens, total, opts.ref, how, serialize(value)), truncated: true };
}

// Cursor from what is really left after every cut: rows kept, or whole lines kept.
function finalCursor(root: Obj, primary: Primary): number | undefined {
  let node: unknown = root;
  for (const k of primary.path) node = isPlainObject(node) ? node[k] : undefined;
  if (primary.kind === "rows") return Array.isArray(node) ? node.length : undefined;
  if (typeof node !== "string") return undefined;
  const lines = node.split("\n");
  const last = lines[lines.length - 1] ?? "";
  if (last.startsWith("…[cut")) return lines.length - 1;
  return last.endsWith("…[cut]") ? Math.max(0, lines.length - 1) : lines.length;
}

function cutPrimaryRows(work: unknown, rows: number): { value: unknown; key: string } | undefined {
  if (Array.isArray(work)) {
    if (work.length <= rows) return undefined;
    return { value: { items: work.slice(0, rows), items_total: work.length, items_shown: rows }, key: "items" };
  }
  if (!isPlainObject(work)) return undefined;
  let bestKey: string | undefined;
  let bestLen = rows;
  for (const [k, v] of Object.entries(work)) {
    if (Array.isArray(v) && v.length > bestLen) [bestKey, bestLen] = [k, v.length];
  }
  if (bestKey === undefined) return undefined;
  sliceArray(work, bestKey, work[bestKey] as unknown[], rows);
  return { value: work, key: bestKey };
}

function cutLines(s: string, keep: number): string {
  const lines = s.split("\n");
  if (lines.length <= keep) return s;
  return `${lines.slice(0, keep).join("\n")}\n…[cut: ${lines.length - keep} of ${lines.length} lines]`;
}

function cutLongText(work: unknown, lines: number): { value: unknown; path: string[] } | undefined {
  if (typeof work === "string") {
    return work.split("\n").length > lines ? { value: { text: cutLines(work, lines) }, path: ["text"] } : undefined;
  }
  if (!isPlainObject(work)) return undefined;
  let first: string[] | undefined;
  const holders: Array<[Obj, string[]]> = [[work, []]];
  for (const [k, v] of Object.entries(work)) if (isPlainObject(v)) holders.push([v, [k]]);
  for (const [holder, base] of holders) {
    for (const [k, v] of Object.entries(holder)) {
      if (typeof v === "string" && v.split("\n").length > lines) {
        holder[k] = cutLines(v, lines);
        first ??= [...base, k];
      }
    }
  }
  return first ? { value: work, path: first } : undefined;
}

function wrapRoot(work: unknown): Obj {
  if (isPlainObject(work)) return work;
  if (Array.isArray(work)) return { items: work };
  if (typeof work === "string") return { text: work };
  return { value: work };
}

interface Node {
  readonly holder: Obj | unknown[];
  readonly key: string | number;
  readonly size: number;
}

// One bottom-up pass: each node's serialized size is computed once per call.
function heaviest(root: Obj): Node | undefined {
  let best: Node | undefined;
  const consider = (holder: Obj | unknown[], key: string | number, size: number): void => {
    if (!best || size > best.size) best = { holder, key, size };
  };
  const sizeOf = (holder: Obj | unknown[], key: string | number, v: unknown, depth: number): number => {
    if (typeof v === "string") {
      const s = serialize(v).length;
      if (v.length > 40) consider(holder, key, s);
      return s;
    }
    if (depth > 16 || v === null || typeof v !== "object") return serialize(v).length;
    if (Array.isArray(v)) {
      let s = 2 + Math.max(0, v.length - 1);
      v.forEach((item, i) => {
        s += sizeOf(v, i, item, depth + 1);
      });
      if (v.length > 1) consider(holder, key, s);
      return s;
    }
    const entries = Object.entries(v as Obj);
    let s = 2 + Math.max(0, entries.length - 1);
    for (const [k, child] of entries) s += serialize(k).length + 1 + sizeOf(v as Obj, k, child, depth + 1);
    return s;
  };
  for (const [k, v] of Object.entries(root)) if (!MARK_KEYS.has(k)) sizeOf(root, k, v, 0);
  return best;
}

// Cuts an array. When an object holds it, the original and the kept count go beside it (<key>_total, <key>_shown).
function sliceArray(holder: Obj | unknown[], key: string | number, arr: unknown[], keep: number): void {
  (holder as Record<string | number, unknown>)[key] = arr.slice(0, keep);
  if (Array.isArray(holder) || typeof key !== "string") return;
  const prev = holder[`${key}_total`];
  holder[`${key}_total`] = typeof prev === "number" ? prev : arr.length;
  holder[`${key}_shown`] = keep;
}

function shrink(node: Node, ratio: number): boolean {
  const holder = node.holder as Record<string | number, unknown>;
  const v = holder[node.key];
  if (Array.isArray(v)) {
    const keep = Math.max(1, Math.min(v.length - 1, Math.floor(v.length * ratio)));
    sliceArray(node.holder, node.key, v, keep);
    return true;
  }
  if (typeof v !== "string") return false;
  const lines = v.split("\n");
  if (lines.length > 2) {
    const keep = Math.max(1, Math.min(lines.length - 2, Math.floor(lines.length * ratio)));
    holder[node.key] = cutLines(v, keep);
    return true;
  }
  const keep = Math.max(8, Math.min(v.length - 16, Math.floor(v.length * ratio) - 16));
  if (keep >= v.length - 8) return false;
  holder[node.key] = `${v.slice(0, keep)}…[cut]`;
  return true;
}

type HowFor = (root: Obj | undefined) => string;

function mark(root: Obj, total: number, ref: string, how: HowFor): Obj {
  root.truncated = true;
  root.total = total;
  root.ref = ref;
  root.how = how(root);
  return root;
}

function cutToChars(s: string, maxChars: number): string {
  if (s.length <= maxChars) return s;
  const lines = s.split("\n");
  let keep = 0;
  for (let used = 0; keep < lines.length && used + (lines[keep] as string).length < maxChars; keep++) {
    used += (lines[keep] as string).length + 1;
  }
  return keep > 0 ? cutLines(s, keep) : `${s.slice(0, maxChars)}…[cut]`;
}

// Coarse pass for far-over inputs: no string beyond the whole budget, no array beyond maxRows.
function coarse(v: unknown, maxChars: number, maxRows: number, depth: number): unknown {
  if (typeof v === "string") return cutToChars(v, maxChars);
  if (depth > 16 || v === null || typeof v !== "object") return v;
  if (Array.isArray(v)) return v.slice(0, maxRows).map((x) => coarse(x, maxChars, maxRows, depth + 1));
  const o: Obj = {};
  for (const [k, c] of Object.entries(v as Obj)) o[k] = coarse(c, maxChars, maxRows, depth + 1);
  // An array cut here keeps its original count, taken from the source object when an earlier cut set it.
  for (const [k, c] of Object.entries(v as Obj)) {
    if (!Array.isArray(c) || c.length <= maxRows) continue;
    const prev = (v as Obj)[`${k}_total`];
    o[`${k}_total`] = typeof prev === "number" ? prev : c.length;
    o[`${k}_shown`] = maxRows;
  }
  return o;
}

// The hint is rewritten after every cut, so a cursor always names the first item not served.
function fit(work: unknown, cap: number, total: number, ref: string, how: HowFor, original: string): Obj {
  let root = mark(wrapRoot(work), total, ref, how);
  if (tokensOf(root) > cap * 4) {
    root = mark(coarse(root, cap * 4, Math.max(1, Math.floor(cap / 8)), 0) as Obj, total, ref, how);
    root.ref = ref;
  }
  for (let i = 0; i < 120; i++) {
    root.how = how(root);
    const t = tokensOf(root);
    if (t <= cap) return root;
    const node = heaviest(root);
    if (!node || !shrink(node, cap / t)) break;
  }
  root.how = how(root);
  return tokensOf(root) <= cap ? root : envelope(original, cap, total, ref);
}

/** Last guard: a char preview of the JSON plus the ref; within the cap unless the ref alone is bigger. */
export function envelope(original: string, cap: number, total: number, ref: string): Obj {
  const out: Obj = { preview: "", truncated: true, total, ref, how: REF_HOW };
  let keep = Math.max(0, cap * 4 - serialize(out).length - 8);
  out.preview = `${original.slice(0, keep)}…`;
  while (keep > 0 && tokensOf(out) > cap) {
    keep = Math.floor(keep * 0.8);
    out.preview = `${original.slice(0, keep)}…`;
  }
  if (tokensOf(out) > cap) delete out.preview;
  if (tokensOf(out) > cap) return { truncated: true, ref, how: REF_HOW };
  return out;
}

/** Caps an error text at the error budget; the tail points to the ref with the full text. */
export function capErrorText(text: string, ref: string, capTokens: number = ERROR_TOKENS): { text: string; cut: boolean } {
  const tail = ` …[error cut; ${REF_HOW}: ${ref}]`;
  const fits = (t: string): boolean => tokensOf([{ type: "text", text: t }]) <= capTokens;
  if (fits(text)) return { text, cut: false };
  let keep = capTokens * 4 - 40 - tail.length;
  while (keep > 0 && !fits(text.slice(0, keep) + tail)) keep = Math.floor(keep * 0.9);
  return { text: text.slice(0, Math.max(0, keep)) + tail, cut: true };
}

/** True when an error text is over the error budget. */
export function errorTooLong(text: string): boolean {
  return tokensOf([{ type: "text", text }]) > ERROR_TOKENS;
}
