// ToolPolicy: the one seam between an MCP tool call and the core. It never reshapes data: it
// injects format, cuts only behind a stored ref, dedupes core-confirmed reads, writes telemetry.

import { isMcpToolError, type McpToolError } from "../errors.js";
import { capErrorText, capResult, errorTooLong, wouldCut } from "./cap.js";
import { classify, normalizeToolName, supportsIfHash, type ToolClass } from "./classes.js";
import { DedupeStore, VERIFIED_WINDOW, dedupeKey, extractHash, isUnchanged, verifiedStub, type DedupeEntry } from "./dedupe.js";
import { isErrorLike } from "./leanShapes.js";
import { currentProfile, type ProfileSetting, type ToolProfile } from "./profile.js";
import { EpochReader, SessionCounter, epochDir, policyHome } from "./sessionFiles.js";
import { FileTelemetry, type TelemetrySink } from "./telemetry.js";
import { HOT_PARAM_TOOLS, currentToolCall, type ToolCallContext } from "./toolCall.js";
import { isPlainObject, serialize } from "./tokens.js";

export type CoreSend = (body: unknown) => Promise<unknown>;
/** Stores a full text in the core (POST /tools/ref.put) and resolves its ref; rejects on failure. */
export type RefPut = (text: string, kind: string) => Promise<string>;

export interface CallCounter {
  /** The call number, or undefined when it is not certain (then no dedupe). */
  next(sessionId: string): number | undefined;
}

export type ReanchorFn = (sid: string, epoch: number) => Promise<Record<string, unknown> | undefined>;

export interface ToolPolicyDeps {
  readonly profile: ProfileSetting;
  readonly counter: CallCounter;
  readonly epochs: { read(sessionId: string): number };
  readonly telemetry: TelemetrySink;
  readonly store?: DedupeStore;
  readonly reanchor?: ReanchorFn;
  readonly reanchorTtlMs?: number;
  readonly clock?: () => number;
  readonly warn?: (line: string) => void;
}

const LEAN_FORMAT: Readonly<Record<ToolClass, "receipt" | "brief" | undefined>> = {
  mutation: "receipt", get: "brief", list: "brief", search: "brief", read: "brief",
  exec: undefined, other: undefined, raw: undefined,
};
const PROXY_ONLY = ["fresh"] as const;
/** Tools whose own `format` param already means receipt|brief|full. */
const FORMAT_COMPATIBLE: ReadonlySet<string> = new Set(["kanban_card-get"]);

interface Plan {
  readonly tool: string;
  readonly cls: ToolClass;
  readonly sid: string;
  readonly callNo: number | undefined;
  readonly profile: ToolProfile;
  body: unknown;
  full: boolean;
  maxChars?: number;
  limitLines?: number;
  key?: string;
  epoch: number;
  verify?: DedupeEntry;
}

interface Finished {
  readonly out: unknown;
  readonly deduped: boolean;
  readonly truncated: boolean;
  readonly refFailed: boolean;
}

const plain = (out: unknown, refFailed = false): Finished => ({ out, deduped: false, truncated: false, refFailed });
const DEFAULT_REANCHOR_TTL_MS = 30 * 60 * 1000;
const MAX_ANCHORED_SESSIONS = 200;
const REANCHOR_TOOLS: ReadonlySet<string> = new Set(["kanban_next-step", "context_compact-resume"]);

export class ToolPolicy {
  readonly #d: ToolPolicyDeps;
  readonly #store: DedupeStore;
  readonly #clock: () => number;
  readonly #warn: (line: string) => void;
  readonly #anchored = new Map<string, { epoch: number; at: number }>();
  #reanchor: ReanchorFn | undefined;
  #wireV1 = false;

  constructor(deps: ToolPolicyDeps) {
    this.#d = deps;
    this.#store = deps.store ?? new DedupeStore();
    this.#clock = deps.clock ?? (() => Date.now());
    this.#warn = deps.warn ?? ((line) => process.stderr.write(`${line}\n`));
    this.#reanchor = deps.reanchor;
  }

  /** Policy from UKAR_TOOL_PROFILE / UKAR_TOOL_POLICY / UKAR_POLICY_HOME / UKAR_EPOCH_DIR. */
  static fromEnv(): ToolPolicy {
    const home = policyHome();
    return new ToolPolicy({
      profile: currentProfile(),
      counter: new SessionCounter(home),
      epochs: new EpochReader(epochDir(home)),
      telemetry: new FileTelemetry(home),
    });
  }

  /** Attaches a fail-open re-anchor provider invoked once per context epoch or TTL window. */
  setReanchor(fn: ReanchorFn | undefined): void {
    this.#reanchor = fn;
  }

  get setting(): ProfileSetting {
    return this.#d.profile;
  }

  /** auto = legacy until a core response carries X-Ukar-Wire: v1; explicit lean/legacy/off win. */
  effectiveProfile(): ToolProfile {
    if (this.#d.profile !== "auto") return this.#d.profile;
    return this.#wireV1 ? "lean" : "legacy";
  }

  /** Records whether the latest core response carried X-Ukar-Wire: v1 (applies from the next call). */
  observeWire(v1: boolean): void {
    this.#wireV1 = v1;
  }

  /** Runs one core call under the policy; outside an MCP tool call it only forwards. */
  async run(endpoint: string, body: unknown, sessionId: string, send: CoreSend, putRef?: RefPut): Promise<unknown> {
    const ctx = currentToolCall();
    if (this.#d.profile === "off" || ctx === undefined) return send(body);
    const t0 = this.#clock();
    let plan: Plan;
    try {
      plan = this.#prepare(ctx, endpoint, body, sessionId);
    } catch (err: unknown) {
      this.#failOpen("prepare", endpoint, err);
      return send(body);
    }
    const raw = await send(plan.body);
    let done: Finished;
    try {
      done = await this.#finish(plan, raw, putRef);
      done = await this.#maybeReanchor(plan, done);
    } catch (err: unknown) {
      this.#failOpen("finish", endpoint, err);
      done = plain(raw);
    }
    this.#record(plan, done, this.#clock() - t0);
    return done.out;
  }

  #prepare(ctx: ToolCallContext, endpoint: string, body: unknown, sid: string): Plan {
    const tool = ctx.tool !== "" ? ctx.tool : normalizeToolName(endpoint);
    if (ctx.callNo === undefined) ctx.callNo = this.#d.counter.next(sid) ?? -1;
    const callNo = ctx.callNo >= 0 ? ctx.callNo : undefined;
    const profile = this.effectiveProfile();
    const cls = classify(tool);
    const epoch = cls !== "raw" && sid !== "" ? this.#d.epochs.read(sid) : 0;
    const plan: Plan = { tool, cls, sid, callNo, profile, body, full: false, epoch };
    if (profile !== "lean" || !isPlainObject(body)) return plan;
    const b: Record<string, unknown> = { ...body };
    for (const [k, v] of Object.entries(ctx.params)) if (b[k] === undefined) b[k] = v;
    const fresh = b.fresh === true;
    for (const k of PROXY_ONLY) delete b[k];
    plan.body = b;
    plan.full = b.full === true || b.format === "full";
    if (typeof b.max_chars === "number") plan.maxChars = b.max_chars;
    if (typeof b.limit === "number") plan.limitLines = b.limit;
    const fmt = LEAN_FORMAT[plan.cls];
    const ownsFormat = ctx.ownKeys.has("format") && !FORMAT_COMPATIBLE.has(tool);
    if (fmt !== undefined && b.format === undefined && b.full !== true && !ownsFormat) b.format = fmt;
    if (!supportsIfHash(tool) || plan.cls === "raw" || sid === "" || callNo === undefined) return plan;
    plan.key = dedupeKey(tool, b);
    if (fresh) return plan;
    const prev = this.#store.get(sid, plan.key);
    if (prev === undefined || prev.epoch !== plan.epoch || prev.hash === undefined) return plan;
    const gap = callNo - prev.call;
    if (gap > 0 && gap < VERIFIED_WINDOW) {
      b.if_hash = prev.hash;
      plan.verify = prev;
    }
    return plan;
  }

  async #maybeReanchor(plan: Plan, done: Finished): Promise<Finished> {
    const isAnchorTool = REANCHOR_TOOLS.has(plan.tool);
    if (this.#reanchor === undefined || (plan.cls === "raw" && !isAnchorTool) || plan.sid === "") return done;
    if (isMcpToolError(done.out) || !isPlainObject(done.out)) return done;
    const now = this.#clock();
    const ttl = this.#d.reanchorTtlMs ?? DEFAULT_REANCHOR_TTL_MS;
    const prev = this.#anchored.get(plan.sid);
    const epochChanged = plan.epoch > 0 && prev?.epoch !== plan.epoch;
    const hooklessDue = isAnchorTool && (prev === undefined || (now - prev.at) >= ttl);
    if (!epochChanged && !hooklessDue) return done;
    let payload: Record<string, unknown> | undefined;
    try {
      payload = await this.#reanchor(plan.sid, plan.epoch);
    } catch (err: unknown) {
      this.#failOpen("reanchor", plan.tool, err);
      return done;
    }
    this.#anchored.delete(plan.sid);
    this.#anchored.set(plan.sid, { epoch: plan.epoch, at: now });
    if (this.#anchored.size > MAX_ANCHORED_SESSIONS) {
      const oldest = this.#anchored.keys().next().value;
      if (oldest !== undefined) this.#anchored.delete(oldest);
    }
    if (payload === undefined) return done;
    return { ...done, out: { ...done.out, _reanchor: payload } };
  }

  async #finish(plan: Plan, raw: unknown, putRef: RefPut | undefined): Promise<Finished> {
    if (plan.profile !== "lean" || plan.cls === "raw") return plain(raw);
    if (isMcpToolError(raw)) return this.#capError(plan, raw, putRef);
    if (plan.verify !== undefined && isUnchanged(raw)) {
      const hash = plan.verify.hash ?? extractHash(raw) ?? "";
      return { out: verifiedStub(plan.verify.call, hash), deduped: true, truncated: false, refFailed: false };
    }
    const errorLike = isErrorLike(raw);
    if (plan.key !== undefined && plan.callNo !== undefined && !errorLike) {
      this.#store.set(plan.sid, plan.key, { call: plan.callNo, hash: extractHash(raw), epoch: plan.epoch });
    }
    const opts = {
      cls: plan.cls, hot: HOT_PARAM_TOOLS.has(plan.tool), full: plan.full,
      maxChars: plan.maxChars, limitLines: plan.limitLines,
    };
    if (!wouldCut(raw, opts)) return plain(raw);
    const text = typeof raw === "string" ? raw : JSON.stringify(raw, null, 2);
    const ref = await this.#store_ref(text, plan, putRef);
    if (ref === undefined) return plain(raw, true);
    if (errorLike) this.#d.telemetry.logError(plan.tool, plan.sid, text);
    const capped = capResult(raw, { ...opts, ref });
    return { out: capped.value, deduped: false, truncated: capped.truncated, refFailed: false };
  }

  async #capError(plan: Plan, raw: McpToolError, putRef: RefPut | undefined): Promise<Finished> {
    let cut = false;
    let refFailed = false;
    const content: McpToolError["content"] = [];
    for (const c of raw.content) {
      if (!errorTooLong(c.text)) {
        content.push(c);
        continue;
      }
      const ref = await this.#store_ref(c.text, plan, putRef);
      if (ref === undefined) {
        refFailed = true;
        content.push(c);
        continue;
      }
      this.#d.telemetry.logError(plan.tool, plan.sid, c.text);
      content.push({ ...c, text: capErrorText(c.text, ref).text });
      cut = true;
    }
    return { out: cut ? { ...raw, content } : raw, deduped: false, truncated: cut, refFailed };
  }

  async #store_ref(text: string, plan: Plan, putRef: RefPut | undefined): Promise<string | undefined> {
    if (putRef === undefined) return undefined;
    try {
      return await putRef(text, plan.tool);
    } catch (err: unknown) {
      this.#failOpen("ref.put", plan.tool, err);
      return undefined;
    }
  }

  #record(plan: Plan, done: Finished, ms: number): void {
    try {
      const error = isMcpToolError(done.out);
      const text = serialize(error ? (done.out as McpToolError).content : done.out);
      this.#d.telemetry.write({
        ts: new Date().toISOString(), tool: plan.tool, class: plan.cls, profile: plan.profile,
        bytes: Buffer.byteLength(text, "utf8"), tokens: Math.ceil(text.length / 4),
        deduped: done.deduped, truncated: done.truncated, ref_failed: done.refFailed, error, session: plan.sid, ms,
      });
    } catch (err: unknown) {
      this.#failOpen("telemetry", plan.tool, err);
    }
  }

  #failOpen(stage: string, endpoint: string, err: unknown): void {
    const msg = err instanceof Error ? err.message : String(err);
    this.#warn(`[ukar-mcp policy] ${stage} failed for ${endpoint}: ${msg.slice(0, 200)}; core result returned unchanged`);
  }
}
