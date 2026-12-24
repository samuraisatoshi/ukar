/**
 * CoreClient — server-only HTTP client for ukar-core.
 *
 * Used by the tRPC BFF (server side) to forward tool calls to a running
 * ukar-core instance. Mirrors the ukar-mcp coreClient contract (same base-url
 * env, same `/tools/<suffix>` convention) but adapted to the Next server
 * runtime: tool failures THROW a typed `CoreError` so tRPC maps them to
 * structured errors for the browser, instead of returning in-band errors.
 *
 * Guardrails:
 *   - Zero business logic; speaks JSON over HTTP only.
 *   - Fail-fast: an explicitly empty/whitespace base URL throws at
 *     construction — it never silently falls back to a fake target.
 *   - Secrets are never logged. Error messages carry only the HTTP status and
 *     the core's own (already-sanitised) error text.
 *
 * This module must only be imported from server code.
 */

import "server-only";

/** Default ukar-core base URL when UKAR_CORE_URL is unset. */
export const DEFAULT_CORE_URL = "http://127.0.0.1:8080";

/**
 * Resolves the ukar-core base URL from the environment.
 *
 * Returns DEFAULT_CORE_URL when UKAR_CORE_URL is unset. When UKAR_CORE_URL is
 * set it must be a non-empty, valid http(s) URL — otherwise this throws
 * (fail-fast: an invalid dependency configuration is fatal, never masked).
 */
export function resolveCoreURL(
  raw: string | undefined = process.env["UKAR_CORE_URL"],
): string {
  if (raw === undefined) return DEFAULT_CORE_URL;
  const trimmed = raw.trim();
  if (trimmed.length === 0) {
    throw new Error("UKAR_CORE_URL is set but empty — refusing to start with an invalid ukar-core target");
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error("UKAR_CORE_URL is not a valid URL — refusing to start with an invalid ukar-core target");
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error(`UKAR_CORE_URL must be http(s), got "${parsed.protocol}"`);
  }
  return trimmed.replace(/\/+$/, "");
}

/** Typed error raised when ukar-core returns a non-2xx response or is unreachable. */
export class CoreError extends Error {
  /** HTTP status code; 0 when the failure was a network/transport error. */
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "CoreError";
    this.status = status;
  }
}

/** Max length of an error message surfaced from the core (defence in depth). */
const MAX_ERROR_LEN = 200;

/**
 * Extracts a safe error message from an ukar-core response body.
 *
 * Only the structured `{"error": "..."}` field is trusted (ukar-core's own
 * sanitised message). A non-JSON body — which could be a verbatim leak from a
 * misconfigured UKAR_CORE_URL target or an upstream proxy — is NOT relayed;
 * a fixed generic phrase is returned instead. The trusted message is also
 * length-capped so an oversized core message cannot be amplified to the browser.
 */
function extractErrorMessage(raw: string): string {
  if (raw.length === 0) return "";
  try {
    const parsed = JSON.parse(raw) as { error?: unknown };
    if (typeof parsed.error === "string") {
      return parsed.error.slice(0, MAX_ERROR_LEN);
    }
  } catch {
    /* not JSON */
  }
  return "ukar-core request failed";
}

/**
 * CoreClient wraps the ukar-core HTTP API for the Next server runtime.
 *
 * The base URL is resolved from the environment by default but can be
 * overridden in tests by passing an explicit `base`.
 */
export class CoreClient {
  readonly #base: string;

  constructor(base: string = resolveCoreURL()) {
    this.#base = base;
  }

  /** The resolved base URL (useful for diagnostics; carries no secrets). */
  get baseURL(): string {
    return this.#base;
  }

  /**
   * GET /health — returns true when ukar-core is reachable and healthy.
   * Never throws; callers treat availability as a boolean.
   */
  async health(): Promise<boolean> {
    try {
      const res = await fetch(`${this.#base}/health`);
      return res.ok;
    } catch {
      return false;
    }
  }

  /**
   * POST `${base}/tools/${name}` with `body` as JSON.
   *
   * On success (2xx) returns the parsed JSON (typed by the caller via T).
   * On HTTP error (4xx/5xx) throws CoreError carrying the status.
   * On network/transport error throws CoreError with status 0.
   */
  async callTool<T = unknown>(name: string, body: unknown = {}): Promise<T> {
    let res: Response;
    try {
      res = await fetch(`${this.#base}/tools/${name}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        cache: "no-store",
      });
    } catch (err: unknown) {
      const detail = err instanceof Error ? err.message : "unknown transport error";
      throw new CoreError(0, `ukar-core unreachable at ${this.#base}: ${detail}`);
    }

    if (!res.ok) {
      const raw = await res.text().catch(() => "");
      const msg = extractErrorMessage(raw) || res.statusText || "request failed";
      throw new CoreError(res.status, msg);
    }

    return res.json() as Promise<T>;
  }
}
