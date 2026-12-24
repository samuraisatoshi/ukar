"use client";

/**
 * Workers grid for the Swarm Live panel.
 *
 * Renders one card per worker (CSS grid, no Cytoscape): worker id, a colored
 * StatusBadge, the optional card ref, the activity tail, and "updated Ns ago".
 * State is supplied live by `useSwarmSSE`; this component is purely
 * presentational.
 */

import { useSwarmSSE } from "./useSwarmSSE";
import { updatedAgoLabel, type WorkerState, type WorkerStatus } from "@/lib/swarm";
import styles from "./swarm.module.css";

const BADGE_CLASS: Record<WorkerStatus, string> = {
  idle: styles.badgeIdle,
  active: styles.badgeActive,
  blocked: styles.badgeBlocked,
  done: styles.badgeDone,
  error: styles.badgeError,
};

function StatusBadge({ status }: { status: WorkerStatus }) {
  return (
    <span className={`${styles.badge} ${BADGE_CLASS[status]}`} data-status={status}>
      {status}
    </span>
  );
}

function WorkerCard({ worker, now }: { worker: WorkerState; now: number }) {
  return (
    <li className={styles.worker}>
      <div className={styles.workerHead}>
        <span className={styles.workerId}>{worker.id}</span>
        <StatusBadge status={worker.status} />
      </div>
      {worker.cardRef ? <div className={styles.cardRef}>{worker.cardRef}</div> : null}
      {worker.detail ? <div className={styles.detail}>{worker.detail}</div> : null}
      <div className={styles.ago}>updated {updatedAgoLabel(worker.updatedAt, now)}</div>
    </li>
  );
}

const CONNECTION_LABEL = {
  connecting: "connecting…",
  live: "live",
  reconnecting: "reconnecting…",
} as const;

export function WorkerBoard() {
  const { workers, connection } = useSwarmSSE();
  const now = Date.now();
  const sorted = [...workers].sort((a, b) => a.id.localeCompare(b.id));

  return (
    <section aria-label="Swarm workers">
      <div className={styles.statusBar}>
        <span className={`${styles.conn} ${styles[connection]}`}>{CONNECTION_LABEL[connection]}</span>
        <span className={styles.count}>
          {sorted.length} {sorted.length === 1 ? "worker" : "workers"}
        </span>
      </div>

      {sorted.length === 0 ? (
        <p className={styles.empty}>No workers yet — start a swarm to see live status.</p>
      ) : (
        <ul className={styles.grid}>
          {sorted.map((w) => (
            <WorkerCard key={w.id} worker={w} now={now} />
          ))}
        </ul>
      )}
    </section>
  );
}
