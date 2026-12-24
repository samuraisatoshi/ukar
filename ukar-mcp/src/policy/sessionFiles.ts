// File adapters of the policy, rooted at UKAR_POLICY_HOME (default ~/.ukar) so tests stay local.
// Counter: one fixed 17-byte record per call, appended in one write, shared by all processes.

import { randomBytes } from "node:crypto";
import { appendFileSync, closeSync, mkdirSync, openSync, readFileSync, readSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

/** Root directory of the policy files. */
export function policyHome(env: NodeJS.ProcessEnv = process.env): string {
  const fromEnv = (env.UKAR_POLICY_HOME ?? "").trim();
  return fromEnv !== "" ? fromEnv : join(homedir(), ".ukar");
}

/** File-safe session id: chars outside [A-Za-z0-9._-] become "_"; "", "." and ".." become "_". */
export function sessionFileName(sessionId: string): string {
  const safe = sessionId.replace(/[^A-Za-z0-9._-]/g, "_");
  return safe === "" || safe === "." || safe === ".." ? "_" : safe;
}

function ensureDir(dir: string): void {
  mkdirSync(dir, { recursive: true, mode: 0o700 });
}

const RECORD = 17;
const TAIL_RECORDS = 512;

// One O_APPEND write of a small record is atomic: each call owns one slot of the file,
// and the slot index of its own random token is its call number.
export class SessionCounter {
  readonly #dir: string;
  #local = 0;

  constructor(home: string) {
    this.#dir = join(home, "session-calls");
  }

  /** The call number, or undefined when the position is not certain (then no dedupe). */
  next(sessionId: string): number | undefined {
    if (sessionId === "") return ++this.#local;
    ensureDir(this.#dir);
    const path = join(this.#dir, sessionFileName(sessionId));
    const token = `${randomBytes(8).toString("hex")}\n`;
    appendFileSync(path, token, { mode: 0o600 });
    const size = statSync(path).size;
    const len = Math.min(size, RECORD * TAIL_RECORDS);
    const buf = Buffer.alloc(len);
    const fd = openSync(path, "r");
    try {
      readSync(fd, buf, 0, len, size - len);
    } finally {
      closeSync(fd);
    }
    const idx = buf.toString("latin1").lastIndexOf(token);
    if (idx < 0) return undefined;
    const offset = size - len + idx;
    return offset % RECORD === 0 ? offset / RECORD + 1 : undefined;
  }
}

/** Epoch directory: UKAR_EPOCH_DIR (same env as the SessionStart hook), else <home>/session-epoch. */
export function epochDir(home: string, env: NodeJS.ProcessEnv = process.env): string {
  const fromEnv = (env.UKAR_EPOCH_DIR ?? "").trim();
  return fromEnv !== "" ? fromEnv : join(home, "session-epoch");
}

/** Session epoch: the number in <epochDir>/<id>, bumped on every SessionStart; a missing file is 0. */
export class EpochReader {
  readonly #dir: string;
  readonly #cache = new Map<string, { mtimeMs: number; size: number; value: number }>();

  constructor(dir: string) {
    this.#dir = dir;
  }

  read(sessionId: string): number {
    const path = join(this.#dir, sessionFileName(sessionId));
    let st;
    try {
      st = statSync(path);
    } catch {
      return 0;
    }
    const hit = this.#cache.get(path);
    if (hit && hit.mtimeMs === st.mtimeMs && hit.size === st.size) return hit.value;
    const raw = readFileSync(path, "utf8").trim();
    const value = Number.parseInt(raw, 10);
    if (!Number.isFinite(value)) throw new Error(`epoch file ${path} holds "${raw.slice(0, 20)}", not a number`);
    this.#cache.set(path, { mtimeMs: st.mtimeMs, size: st.size, value });
    return value;
  }
}
