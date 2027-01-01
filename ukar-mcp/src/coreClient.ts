/**
 * CoreClient — thin HTTP client for ukar-core.
 *
 * Responsibilities:
 *   - GET /health    → liveness check (returns boolean, never throws)
 *   - POST /tools/*  → forward tool calls, map errors to McpToolError
 *
 * Zero business logic: no payload transformation beyond what is needed to
 * speak JSON over HTTP. Secrets never appear in this layer.
 */

import { readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { UKAR_CORE_URL } from "./config.js";
import { currentCaller, OPENCODE_SESSION_PREFIX } from "./callerContext.js";
import { ToolPolicy } from "./policy/toolPolicy.js";
import {
  detectExplicitWorkspaceConflict,
  extractExplicitWorkspace,
  needsResolvedWorkspace,
  unresolvedWorkspaceError,
} from "./workspaceGuard.js";

/** Supplies filesystem paths for MCP client roots when cwd is not registered. */
export type RootsProvider = () => Promise<readonly string[]>;

/** The wire probe gives up after this long; a slow core must not delay the start. */
const HEALTH_TIMEOUT_MS = 2000;
const UKAR_API_TOKEN = process.env.UKAR_API_TOKEN ?? "";
const UKAR_WS_ENV = process.env.UKAR_WORKSPACE_ID ?? "";

// CD-912: per-session file keyed by parent PID (Claude Code process).
// Each Claude Code instance has a unique PID — no race between concurrent sessions.
// Falls back to the legacy global file (CD-904 backward compat).
const UKAR_SESSION_ID_FILE_PER_SESSION = join(homedir(), ".config", "ukar", "sessions", String(process.ppid));
const UKAR_SESSION_ID_FILE_LEGACY = join(homedir(), ".claude", "ukar-session-id");
// CD-1163: stable coordination key shared by the a2a hooks and this MCP process —
// both are children of the same `claude` process and inherit CLAUDE_CODE_SESSION_ID.
// The hooks write sessions-by-cc/<CLAUDE_CODE_SESSION_ID> = the announced session_id,
// so the MCP injects the SAME identity the roster holds (immune to ppid/global drift).
const UKAR_SESSION_ID_FILE_BY_CC = process.env.CLAUDE_CODE_SESSION_ID
  ? join(homedir(), ".config", "ukar", "sessions-by-cc", process.env.CLAUDE_CODE_SESSION_ID)
  : "";
// Coordination files in precedence order (CD-1163): by-CC, then per-ppid, then legacy.
const DEFAULT_SESSION_FILES: readonly string[] = [
  UKAR_SESSION_ID_FILE_BY_CC,
  UKAR_SESSION_ID_FILE_PER_SESSION,
  UKAR_SESSION_ID_FILE_LEGACY,
];
// CD-1279: per-session durable identity credential cache written by
// a2a-session.js after bootstrapping over the UDS. Presenting its secret lets
// the server-side identity gate (CD-1273) accept this session's iam/send once
// enforcement is turned on.
const UKAR_IDENTITY_DIR = join(homedir(), ".config", "ukar", "identity");

function authHeaders(): Record<string, string> {
  return UKAR_API_TOKEN ? { Authorization: `Bearer ${UKAR_API_TOKEN}` } : {};
}
import {
  coreStatusToMcpError,
  isMcpToolError,
  networkErrorToMcpError,
  type McpToolError,
} from "./errors.js";

/** Union of a successful (unknown JSON) response and an in-band error. */
export type CoreResult = unknown | McpToolError;

/** Extracts the plain error message from an ukar-core JSON error body. */
function extractErrorMessage(raw: string): string {
  if (raw.length === 0) return "";
  try {
    const parsed = JSON.parse(raw) as { error?: unknown };
    if (typeof parsed.error === "string") return parsed.error;
  } catch {
    /* not JSON */
  }
  return raw;
}

/**
 * CoreClient wraps the ukar-core HTTP API.
 *
 * The base URL is read from config by default but can be overridden in tests
 * by passing an explicit `base` argument to the constructor.
 */
export class CoreClient {
  readonly #base: string;
  readonly #sessionFiles: readonly string[];
  readonly #policy: ToolPolicy;

  constructor(
    base: string = UKAR_CORE_URL,
    sessionFiles: readonly string[] = DEFAULT_SESSION_FILES,
    policy?: ToolPolicy,
  ) {
    this.#base = base;
    this.#sessionFiles = sessionFiles;
    this.#policy = policy ?? ToolPolicy.fromEnv();
    if (policy === undefined) {
      this.#policy.setReanchor((sid) => this.#fetchReanchor(sid));
    }
  }

  async #fetchReanchor(sessionId: string): Promise<Record<string, unknown> | undefined> {
    try {
      const ws = await this.#wsHeaders();
      const wsId = ws["X-Ukar-Workspace"] ?? "";
      if (wsId === "") return undefined;
      const res = await fetch(`${this.#base}/tools/episodic.reanchor-brief`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...authHeaders(), ...ws },
        body: JSON.stringify({ workspace_id: wsId, session_id: sessionId }),
        signal: AbortSignal.timeout(250),
      });
      if (!res.ok) return undefined;
      const data = (await res.json()) as {
        live_cards?: Array<{ id?: string; status?: string }>;
        kanban_rule?: string;
        latest_checkpoint?: string;
        active_antigens?: string[];
        invariants?: string[];
      };
      const out: Record<string, unknown> = {
        live_cards: (data.live_cards ?? []).slice(0, 3).map((c) => `${c.id ?? ""}:${c.status ?? ""}`),
        kanban_rule: "Verify live card status with kanban_card-get.",
      };
      if (data.latest_checkpoint) out.latest_checkpoint = data.latest_checkpoint.slice(0, 140);
      if (Array.isArray(data.active_antigens) && data.active_antigens.length > 0) {
        out.active_antigens = data.active_antigens.slice(0, 2).map((a) => a.slice(0, 80));
      }
      if (Array.isArray(data.invariants) && data.invariants.length > 0) {
        out.invariants = data.invariants.slice(0, 3).map((i) => i.slice(0, 70));
      }
      // Keep compact budget (<= 480 chars / <= 120 tokens).
      if (JSON.stringify(out).length > 480) {
        delete out.invariants;
      }
      return out;
    } catch {
      return undefined;
    }
  }

  /** Output policy of this client (CD-UKAR-RECEIPT-REFERENCE-CONTRACT). */
  get toolPolicy(): ToolPolicy {
    return this.#policy;
  }

  // Workspace bound to this session, resolved lazily from the launch cwd (CD-689):
  // the directory the MCP server was spawned in maps to a registered workspace via
  // ukar-core's path-prefix resolver. Cached only on SUCCESS (or when UKAR_WORKSPACE_ID
  // env override is set) — an unresolved attempt is retried on the next call rather
  // than latched into a permanent negative cache (CD-MCP-WORKSPACE-RESOLVE-NEGATIVE-CACHE):
  // a workspace registered after this process started (e.g. by a sibling session)
  // must become resolvable without restarting the MCP server. null returned (not
  // cached) = unresolved → workspaceGuard refuses scoped calls (CD-WORKSPACE-GLOBAL-PIN).
  #wsId: string | null | undefined = undefined;
  // In-flight resolution shared by concurrent callers so a burst of tool calls
  // before the first resolve-path response lands fires one POST, not N.
  #wsPending: Promise<string | null> | undefined;
  #rootsProvider: RootsProvider | undefined;

  /** Registers an MCP roots fallback provider used when process.cwd() is unresolved. */
  setRootsProvider(provider: RootsProvider): void {
    this.#rootsProvider = provider;
  }

  /** Clears cached workspace resolution unless pinned by UKAR_WORKSPACE_ID. */
  invalidateWorkspace(): void {
    if (!UKAR_WS_ENV) {
      this.#wsId = undefined;
    }
    this.#wsPending = undefined;
  }

  async #resolvePath(dir: string): Promise<string | null> {
    try {
      // workspace.resolve-path does server-side longest-dir-prefix matching
      // (FindByDirectoryPrefix). workspace.resolve (?q=) is a name search and
      // does NOT resolve a filesystem path — using it was a no-op (CD-690).
      const res = await fetch(`${this.#base}/tools/workspace.resolve-path`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...authHeaders() },
        body: JSON.stringify({ path: dir }),
      });
      if (res.ok) {
        const data = (await res.json()) as {
          disambiguation_required?: boolean;
          workspace?: { ID?: string } | null;
        };
        if (!data.disambiguation_required && data.workspace && data.workspace.ID) {
          return data.workspace.ID;
        }
      }
    } catch {
      /* unresolved → fail closed unless a root or explicit workspace_id resolves */
    }
    return null;
  }

  async #workspace(): Promise<string | null> {
    if (this.#wsId !== undefined) return this.#wsId;
    if (UKAR_WS_ENV) {
      this.#wsId = UKAR_WS_ENV;
      return this.#wsId;
    }
    if (this.#wsPending) return this.#wsPending;

    const resolve = async (): Promise<string | null> => {
      const cwd = process.cwd();
      let resolved: string | null = await this.#resolvePath(cwd);
      if (!resolved && this.#rootsProvider) {
        let roots: readonly string[] = [];
        try {
          roots = await this.#rootsProvider();
        } catch {
          roots = [];
        }
        const uniqueRoots = new Set<string>();
        for (const root of roots) {
          if (root && root !== cwd) uniqueRoots.add(root);
        }
        const resolvedIds = new Set<string>();
        for (const rootPath of uniqueRoots) {
          const id = await this.#resolvePath(rootPath);
          if (id) resolvedIds.add(id);
        }
        if (resolvedIds.size === 1) {
          resolved = [...resolvedIds][0] ?? null;
        }
      }
      // Only latch a successful resolution. Leaving #wsId as undefined on
      // failure lets the next call retry instead of being stuck forever.
      if (resolved) this.#wsId = resolved;
      this.#wsPending = undefined;
      return resolved;
    };

    this.#wsPending = resolve();
    return this.#wsPending;
  }

  // X-Ukar-Workspace header for the resolved session workspace, or {} when unresolved.
  async #wsHeaders(): Promise<Record<string, string>> {
    const id = await this.#workspace();
    return id ? { "X-Ukar-Workspace": id } : {};
  }

  // X-Ukar-Session-ID — CD-1163: prefer the by-CC coordination file (immune to
  // ppid reuse and to the shared global file being overwritten by the last session
  // to start), then the legacy per-ppid file, then the global file. Read fresh.
  #sessionHeaders(): Record<string, string> {
    const id = this.#resolveSessionID();
    return id ? { "X-Ukar-Session-ID": id } : {};
  }

  // Resolves the announced session_id of the call being served. OpenCode V2 shares
  // one proxy process (and its parent) among every conversation, so for that host
  // the call's own conversation id is the only truthful source; without it the
  // call carries no session, never a file that names another session. Every other
  // host keeps the coordination files (by-CC, then per-ppid, then legacy).
  #resolveSessionID(): string {
    const caller = currentCaller();
    if (caller?.conversationId) return `${OPENCODE_SESSION_PREFIX}${caller.conversationId}`;
    if (caller?.openCodeHost) return "";
    for (const path of this.#sessionFiles) {
      if (!path) continue;
      try {
        const id = readFileSync(path, "utf8").trim();
        if (id) return id;
      } catch {
        /* file absent — try next */
      }
    }
    return "";
  }

  // X-Ukar-Identity-Secret — CD-1279: the durable identity credential cached for
  // this session, so the server-side gate accepts iam/send under enforcement.
  // Returns {} when no credential has been bootstrapped (gate off/warn tolerate).
  #identityHeaders(): Record<string, string> {
    const sid = this.#resolveSessionID();
    if (!sid) return {};
    try {
      const rec = JSON.parse(readFileSync(join(UKAR_IDENTITY_DIR, `${sid}.json`), "utf8")) as { secret?: string };
      if (rec && typeof rec.secret === "string" && rec.secret) {
        return { "X-Ukar-Identity-Secret": rec.secret };
      }
    } catch {
      /* no cached identity — omit */
    }
    return {};
  }


  /**
   * Calls GET /health. This is the wire probe: the bootstrap awaits it before it
   * registers the tools, so an X-Ukar-Wire: v1 answer selects lean before the first
   * tool call (CD-MCP-WIRE-PROBE-AT-START). An explicit profile setting still wins.
   * Returns true when the core is reachable and healthy, false otherwise. Never
   * throws, and it gives up after timeoutMs, so a failed probe keeps legacy and
   * never blocks the start.
   */
  async health(timeoutMs: number = HEALTH_TIMEOUT_MS): Promise<boolean> {
    try {
      const res = await fetch(`${this.#base}/health`, { signal: AbortSignal.timeout(timeoutMs) });
      this.#policy.observeWire(hasWireV1(res));
      return res.ok;
    } catch {
      return false;
    }
  }

  /**
   * Calls POST `${base}/tools/${name}` with `body` as JSON.
   *
   * On success (2xx) returns the parsed JSON response.
   * On HTTP error (4xx/5xx) returns a McpToolError — never throws.
   * On network/timeout error returns a McpToolError — never throws.
   */
  async callTool(name: string, body: unknown): Promise<CoreResult> {
    return this.#policy.run(name, body, this.#resolveSessionID(), (b) =>
      this.#post(name, b, { ...this.#sessionHeaders(), ...this.#identityHeaders() }), this.#refPut);
  }

  /**
   * Calls POST `${base}/tools/${name}` with `body` as JSON and extra headers.
   * Used for endpoints that require request-scoped headers (e.g. X-Agent-Instance-ID).
   */
  async callToolWithHeaders(
    name: string,
    body: unknown,
    headers: Record<string, string> = {},
  ): Promise<CoreResult> {
    return this.#policy.run(name, body, this.#resolveSessionID(), (b) => this.#post(name, b, headers), this.#refPut);
  }

  /**
   * Calls GET `${base}/tools/${name}` with params as query string.
   * Used for read-only endpoints registered as GET in the Go router.
   */
  async callToolGet(name: string, params: Record<string, string> = {}): Promise<CoreResult> {
    return this.#policy.run(name, params, this.#resolveSessionID(), (b) => this.#get(name, toQuery(b)), this.#refPut);
  }

  // Stores a full text before a cut (POST /tools/ref.put); rejects so the policy keeps the full result.
  readonly #refPut = async (text: string, kind: string): Promise<string> => {
    const r = await this.#post("ref.put", { text, kind }, { ...this.#sessionHeaders(), ...this.#identityHeaders() });
    if (isMcpToolError(r)) throw new Error(`ref.put failed: ${r.content[0]?.text.slice(0, 120) ?? "no detail"}`);
    const ref = (r as { ref?: unknown } | null)?.ref;
    if (typeof ref !== "string" || ref === "") throw new Error("ref.put answered without a ref");
    return ref;
  };

  async #post(name: string, body: unknown, extra: Record<string, string>): Promise<CoreResult> {
    const conflict = detectExplicitWorkspaceConflict(body, UKAR_WS_ENV || null, name);
    if (conflict) return { isError: true, content: [{ type: "text", text: conflict }] };
    let ws = await this.#wsHeaders();
    if (!ws["X-Ukar-Workspace"]) {
      const explicit = extractExplicitWorkspace(body, name);
      if (explicit) {
        ws = { "X-Ukar-Workspace": explicit };
      } else if (needsResolvedWorkspace(name, body)) {
        return unresolvedWorkspaceError(name, process.cwd());
      }
    }
    try {
      const res = await fetch(`${this.#base}/tools/${name}`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...authHeaders(), ...ws, ...extra },
        body: JSON.stringify(body),
      });
      this.#policy.observeWire(hasWireV1(res));

      if (!res.ok) {
        const raw = await res.text().catch(() => "");
        return coreStatusToMcpError(res.status, extractErrorMessage(raw));
      }

      return res.json() as Promise<unknown>;
    } catch (err: unknown) {
      return networkErrorToMcpError(err);
    }
  }

  async #get(name: string, params: Record<string, string>): Promise<CoreResult> {
    const conflict = detectExplicitWorkspaceConflict(params, UKAR_WS_ENV || null, name);
    if (conflict) return { isError: true, content: [{ type: "text", text: conflict }] };
    let ws = await this.#wsHeaders();
    if (!ws["X-Ukar-Workspace"]) {
      const explicit = extractExplicitWorkspace(params, name);
      if (explicit) {
        ws = { "X-Ukar-Workspace": explicit };
      } else if (needsResolvedWorkspace(name, params)) {
        return unresolvedWorkspaceError(name, process.cwd());
      }
    }
    try {
      const qs = new URLSearchParams(params).toString();
      const url = `${this.#base}/tools/${name}${qs ? "?" + qs : ""}`;
      const res = await fetch(url, { method: "GET", headers: { ...authHeaders(), ...ws } });
      this.#policy.observeWire(hasWireV1(res));

      if (!res.ok) {
        const raw = await res.text().catch(() => "");
        return coreStatusToMcpError(res.status, extractErrorMessage(raw));
      }

      return res.json() as Promise<unknown>;
    } catch (err: unknown) {
      return networkErrorToMcpError(err);
    }
  }
}

// Capability signal of the wire contract v1; test doubles without headers count as absent.
function hasWireV1(res: { headers?: { get?: (name: string) => string | null } }): boolean {
  return typeof res.headers?.get === "function" && res.headers.get("X-Ukar-Wire") === "v1";
}

// GET params after the policy: injected values (format, full) become strings.
function toQuery(b: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (b === null || typeof b !== "object") return out;
  for (const [k, v] of Object.entries(b as Record<string, unknown>)) {
    if (v !== undefined) out[k] = typeof v === "string" ? v : JSON.stringify(v);
  }
  return out;
}
