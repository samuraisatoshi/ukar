// Safe dedupe memory: per session, if_hash reads only. A stub needs the core's "unchanged"
// answer; changes made outside UKAR (native Edit, Bash) are invisible to the proxy.

import { createHash } from "node:crypto";
import { canonicalJson, isPlainObject } from "./tokens.js";

export const VERIFIED_WINDOW = 10;
const MAX_KEYS_PER_SESSION = 500;

export interface DedupeEntry {
  readonly call: number;
  readonly hash: string | undefined;
  readonly epoch: number;
}

/** Arguments that never take part in the dedupe key. */
const KEY_EXCLUDED: ReadonlySet<string> = new Set(["fresh", "if_hash", "if_rev"]);

export function dedupeKey(tool: string, body: Record<string, unknown>): string {
  const args: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(body)) if (!KEY_EXCLUDED.has(k)) args[k] = v;
  return createHash("sha256").update(`${tool}\n${canonicalJson(args)}`).digest("hex").slice(0, 32);
}

/** The core's answer to an if_hash read of an unchanged object (one place for that shape). */
export function isUnchanged(result: unknown): boolean {
  return isPlainObject(result) && result.unchanged === true;
}

/** Hash or revision a read result carries, if any. */
export function extractHash(result: unknown): string | undefined {
  if (!isPlainObject(result)) return undefined;
  for (const k of ["hash", "rev", "content_hash", "sha256"]) {
    const v = result[k];
    if (typeof v === "string" && v !== "") return v;
    if (typeof v === "number") return String(v);
  }
  return undefined;
}

export function verifiedStub(call: number, hash: string): Record<string, unknown> {
  return { unchanged: true, same_as_call: call, hash: hash.slice(0, 64) };
}

export class DedupeStore {
  readonly #sessions = new Map<string, Map<string, DedupeEntry>>();

  get(session: string, key: string): DedupeEntry | undefined {
    return this.#sessions.get(session)?.get(key);
  }

  set(session: string, key: string, entry: DedupeEntry): void {
    let m = this.#sessions.get(session);
    if (!m) {
      m = new Map();
      this.#sessions.set(session, m);
    }
    m.delete(key);
    m.set(key, entry);
    if (m.size > MAX_KEYS_PER_SESSION) {
      const oldest = m.keys().next().value;
      if (oldest !== undefined) m.delete(oldest);
    }
  }
}
