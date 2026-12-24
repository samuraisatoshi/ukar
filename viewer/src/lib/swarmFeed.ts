/**
 * SwarmFeed — framework-free orchestration of the live swarm subscription.
 *
 * Seeds worker state from a snapshot, opens one event source per worker, folds
 * incoming events through the pure `applyEvent` projection, and reconnects a
 * dropped source after `reconnectMs`. All side-effecting collaborators
 * (event-source factory, fetch, timers, clock) are injected, so the whole
 * lifecycle is unit-testable in a node environment with mocks — no DOM, no
 * React. The React hook (`useSwarmSSE`) is a thin adapter over this class.
 */

import { applyEvent, seedFromSnapshot, type SwarmEvent, type WorkerState } from "./swarm";

/** Default delay before re-establishing a dropped source. */
export const RECONNECT_MS = 2000;

export type SwarmConnection = "connecting" | "live" | "reconnecting";

export interface SwarmFeedState {
  workers: Record<string, WorkerState>;
  connection: SwarmConnection;
}

/** Minimal shape of an EventSource the feed needs (browser EventSource satisfies it). */
export interface EventSourceLike {
  onopen: ((ev: unknown) => void) | null;
  onmessage: ((ev: { data: string }) => void) | null;
  onerror: ((ev: unknown) => void) | null;
  close(): void;
}

export interface SwarmFeedDeps {
  /** Fetches the /swarm/snapshot map; rejects/empties tolerated by the feed. */
  fetchSnapshot: () => Promise<Record<string, unknown>>;
  /** Opens an event source for one worker id. */
  createSource: (workerId: string) => EventSourceLike;
  /** Timer hooks (defaults to global setTimeout/clearTimeout in the browser). */
  setTimer?: (fn: () => void, ms: number) => unknown;
  clearTimer?: (handle: unknown) => void;
  /** Monotonic-enough clock in epoch ms. */
  now: () => number;
  /** Notified whenever the projected state changes. */
  onChange: (state: SwarmFeedState) => void;
  reconnectMs?: number;
}

export class SwarmFeed {
  #workers: Record<string, WorkerState> = {};
  #connection: SwarmConnection = "connecting";
  readonly #sources = new Map<string, EventSourceLike>();
  readonly #timers = new Map<string, unknown>();
  #stopped = false;
  readonly #deps: SwarmFeedDeps;
  readonly #reconnectMs: number;

  constructor(deps: SwarmFeedDeps) {
    this.#deps = deps;
    this.#reconnectMs = deps.reconnectMs ?? RECONNECT_MS;
  }

  /** Seeds from the snapshot and opens a source per known worker. */
  async start(): Promise<void> {
    let snapshot: Record<string, unknown> = {};
    try {
      snapshot = await this.#deps.fetchSnapshot();
    } catch {
      /* snapshot unavailable — start empty, sources may still arrive later */
    }
    if (this.#stopped) return;

    this.#workers = seedFromSnapshot(snapshot, this.#deps.now());
    const ids = Object.keys(this.#workers);
    this.#connection = ids.length > 0 ? "connecting" : "reconnecting";
    this.#emit();
    for (const id of ids) this.#connect(id);
  }

  /** Tears down every source and pending reconnect timer. Idempotent. */
  stop(): void {
    this.#stopped = true;
    for (const es of this.#sources.values()) es.close();
    for (const t of this.#timers.values()) this.#clearTimer(t);
    this.#sources.clear();
    this.#timers.clear();
  }

  #connect(workerId: string): void {
    if (this.#stopped || this.#sources.has(workerId)) return;
    const es = this.#deps.createSource(workerId);
    this.#sources.set(workerId, es);

    es.onopen = () => {
      if (this.#stopped) return;
      this.#connection = "live";
      this.#emit();
    };
    es.onmessage = (ev) => {
      let event: SwarmEvent;
      try {
        event = JSON.parse(ev.data) as SwarmEvent;
      } catch {
        return; // never crash the feed on a malformed frame
      }
      this.#workers = {
        ...this.#workers,
        [event.workerId]: applyEvent(this.#workers[event.workerId], event),
      };
      this.#emit();
    };
    es.onerror = () => {
      es.close();
      this.#sources.delete(workerId);
      if (this.#stopped) return;
      this.#connection = "reconnecting";
      this.#emit();
      const handle = this.#setTimer(() => {
        this.#timers.delete(workerId);
        this.#connect(workerId);
      }, this.#reconnectMs);
      this.#timers.set(workerId, handle);
    };
  }

  #emit(): void {
    this.#deps.onChange({ workers: { ...this.#workers }, connection: this.#connection });
  }

  #setTimer(fn: () => void, ms: number): unknown {
    return (this.#deps.setTimer ?? globalThis.setTimeout)(fn, ms);
  }

  #clearTimer(handle: unknown): void {
    (this.#deps.clearTimer ?? globalThis.clearTimeout)(handle as never);
  }
}
