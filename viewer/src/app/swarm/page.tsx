"use client";

/**
 * Swarm Live panel — /swarm.
 *
 * Title + the live Worker board. The board subscribes to ukar-core's SSE feed
 * (via the same-origin BFF proxy) and updates worker status in place, without
 * a page reload.
 */

import { WorkerBoard } from "./WorkerBoard";
import styles from "./swarm.module.css";

export default function SwarmPage() {
  return (
    <main className={styles.page}>
      <h1>Swarm Live</h1>
      <WorkerBoard />
    </main>
  );
}
