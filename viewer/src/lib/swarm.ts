/**
 * Swarm worker types and the pure event projection.
 *
 * Mirrors the ukar-core wire contract (internal/infra/httpapi/swarm_sse.go):
 *   - SSE  GET /swarm/events?worker_id=<id>  →  data: <SwarmEvent json>\n\n
 *   - JSON GET /swarm/snapshot               →  { "<workerId>": "<status>" }
 *
 * The board derives its state from a LOCAL projection of received events
 * (`applyEvent`) rather than polling — exactly the ukar-core FSM, restated for
 * the client. Everything here is pure and React-free so it is unit-testable.
 */

/** Lifecycle state of a swarm worker (matches swarm.SwarmWorkerStatus). */
export type WorkerStatus = "idle" | "active" | "blocked" | "done" | "error";

/** All worker statuses, in display order. */
export const WORKER_STATUSES: readonly WorkerStatus[] = [
  "idle",
  "active",
  "blocked",
  "done",
  "error",
] as const;

/** Narrowing guard for an unknown status string off the wire. */
export function isWorkerStatus(v: unknown): v is WorkerStatus {
  return typeof v === "string" && (WORKER_STATUSES as readonly string[]).includes(v);
}

/** Event kinds emitted by ukar-core (matches swarm.EventKind). */
export type SwarmEventKind =
  | "worker-started"
  | "worker-progressed"
  | "worker-idled"
  | "worker-blocked"
  | "worker-completed"
  | "worker-failed";

/** Wire DTO for a swarm event (matches the `sseEvent` struct, camelCase JSON). */
export interface SwarmEvent {
  id: string;
  workerId: string;
  at: number; // epoch ms
  kind: SwarmEventKind;
  cardRef?: string;
  tail?: string;
  tailAt?: number;
  reason?: string;
  err?: string;
}

/** Projected, render-ready state of a single worker. */
export interface WorkerState {
  id: string;
  status: WorkerStatus;
  cardRef?: string;
  /** Last activity tail (worker-progressed) or reason/error text. */
  detail?: string;
  /** Epoch ms of the most recent event applied to this worker. */
  updatedAt: number;
}

/** Maps an event kind to the status it drives (matches expectedTransition). */
const STATUS_BY_KIND: Record<SwarmEventKind, WorkerStatus> = {
  "worker-started": "active",
  "worker-progressed": "active",
  "worker-idled": "idle",
  "worker-blocked": "blocked",
  "worker-completed": "done",
  "worker-failed": "error",
};

/** Resolves the target status for an event kind. */
export function statusForKind(kind: SwarmEventKind): WorkerStatus {
  return STATUS_BY_KIND[kind];
}

/** Builds the human-facing detail line for an event, if any. */
function detailFor(event: SwarmEvent): string | undefined {
  switch (event.kind) {
    case "worker-progressed":
      return event.tail || undefined;
    case "worker-blocked":
      return event.reason || undefined;
    case "worker-failed":
      return event.err || undefined;
    default:
      return undefined;
  }
}

/**
 * Folds a single event into a worker's state.
 *
 * `prev` is undefined the first time a worker is seen. Status always follows
 * the event kind; cardRef and detail carry over when the event omits them so
 * the board keeps the last known context. `updatedAt` only advances — an
 * out-of-order (older) event refreshes payload fields but never rewinds time.
 */
export function applyEvent(prev: WorkerState | undefined, event: SwarmEvent): WorkerState {
  const detail = detailFor(event);
  return {
    id: event.workerId,
    status: statusForKind(event.kind),
    cardRef: event.cardRef || prev?.cardRef,
    detail: detail ?? prev?.detail,
    updatedAt: Math.max(event.at, prev?.updatedAt ?? 0),
  };
}

/**
 * Seeds an initial worker map from a /swarm/snapshot response. Unknown status
 * values are skipped (fail-closed) rather than coerced to a fake state.
 */
export function seedFromSnapshot(
  snapshot: Record<string, unknown>,
  now: number,
): Record<string, WorkerState> {
  const out: Record<string, WorkerState> = {};
  for (const [id, status] of Object.entries(snapshot)) {
    if (isWorkerStatus(status)) {
      out[id] = { id, status, updatedAt: now };
    }
  }
  return out;
}

/** "updated Ns ago" from an epoch-ms timestamp; "never" when unknown. */
export function updatedAgoLabel(updatedAt: number, now: number): string {
  if (updatedAt <= 0) return "never";
  const secs = Math.max(0, Math.floor((now - updatedAt) / 1000));
  if (secs < 1) return "just now";
  return `${secs}s ago`;
}
