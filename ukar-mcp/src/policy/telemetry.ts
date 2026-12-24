// Telemetry: one JSON line per call, no content, no argument values; write errors are swallowed.
// The proxy log keeps tool, size and sha256 of a capped error, never its text.

import { createHash } from "node:crypto";
import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import type { ToolClass } from "./classes.js";
import type { ToolProfile } from "./profile.js";

export interface TelemetryRecord {
  readonly ts: string;
  readonly tool: string;
  readonly class: ToolClass;
  readonly profile: ToolProfile;
  readonly bytes: number;
  readonly tokens: number;
  readonly deduped: boolean;
  readonly truncated: boolean;
  readonly ref_failed: boolean;
  readonly error: boolean;
  readonly session: string;
  readonly ms: number;
}

export interface TelemetrySink {
  write(rec: TelemetryRecord): void;
  /** Records that an error text was capped: only its size and sha256. */
  logError(tool: string, session: string, text: string): void;
}

/** Size and sha256 of a text; what the proxy log may keep of an error. */
export function fingerprint(text: string): { size: number; sha256: string } {
  return { size: Buffer.byteLength(text, "utf8"), sha256: createHash("sha256").update(text).digest("hex") };
}

function day(d: Date): string {
  return d.toISOString().slice(0, 10).replace(/-/g, "");
}

/** Appends to <home>/telemetry/tool-output-<YYYYMMDD>.jsonl and <home>/logs (mode 0600). */
export class FileTelemetry implements TelemetrySink {
  readonly #home: string;
  readonly #now: () => Date;

  constructor(home: string, now: () => Date = () => new Date()) {
    this.#home = home;
    this.#now = now;
  }

  write(rec: TelemetryRecord): void {
    this.#append("telemetry", `tool-output-${day(this.#now())}.jsonl`, `${JSON.stringify(rec)}\n`);
  }

  logError(tool: string, session: string, text: string): void {
    const line = JSON.stringify({ ts: this.#now().toISOString(), tool, session, ...fingerprint(text) });
    this.#append("logs", `ukar-mcp-proxy-${day(this.#now())}.log`, `${line}\n`);
  }

  #append(sub: string, file: string, line: string): void {
    try {
      const dir = join(this.#home, sub);
      mkdirSync(dir, { recursive: true, mode: 0o700 });
      appendFileSync(join(dir, file), line, { mode: 0o600 });
    } catch {
      /* telemetry must never break a call */
    }
  }
}
