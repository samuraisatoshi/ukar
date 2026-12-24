"use client";

/**
 * Read-only deploy view.
 *
 * Enter (or link with ?id=) a pipeline ID; the page queries the BFF
 * `deploy.pipeline` and renders status/stage/version, a history timeline and
 * the gate list. Same live-polling treatment as the board, paused on error.
 * A core failure surfaces the core's message — never a faked pipeline.
 */

import { Suspense, useState } from "react";
import { useSearchParams } from "next/navigation";
import { trpc } from "@/lib/trpc";
import { BOARD_POLL_MS } from "@/lib/config";
import styles from "./deploy.module.css";

function gateClass(status: string): string {
  if (status === "passed") return styles.gatePassed;
  if (status === "failed") return styles.gateFailed;
  if (status === "skipped") return styles.gateSkipped;
  return styles.gatePending;
}

function DeployView() {
  const params = useSearchParams();
  const [id, setId] = useState(params.get("id") ?? "");
  const [submitted, setSubmitted] = useState(params.get("id") ?? "");

  const pipeline = trpc.deploy.pipeline.useQuery(
    { id: submitted },
    {
      enabled: submitted.length > 0,
      refetchInterval: (query) =>
        query.state.status === "error" ? false : BOARD_POLL_MS,
    },
  );

  return (
    <main className={styles.page}>
      <h1>Deploy</h1>

      <form
        className={styles.form}
        onSubmit={(e) => {
          e.preventDefault();
          setSubmitted(id.trim());
        }}
      >
        <input
          className={styles.input}
          placeholder="pipeline id (e.g. pl-001)"
          value={id}
          onChange={(e) => setId(e.target.value)}
          aria-label="Pipeline ID"
        />
        <button type="submit" className={styles.button} disabled={id.trim().length === 0}>
          View
        </button>
      </form>

      {submitted.length === 0 ? (
        <p className={styles.hint}>Enter a pipeline ID to view its live status.</p>
      ) : null}

      {pipeline.isPending && submitted.length > 0 ? (
        <p className={styles.hint}>Loading pipeline…</p>
      ) : null}

      {pipeline.isError ? (
        <div className={`${styles.status} ${styles.error}`} role="alert">
          <strong>Pipeline unavailable.</strong> {pipeline.error.message}
        </div>
      ) : null}

      {pipeline.data ? (
        <section aria-label="Pipeline detail">
          <div className={styles.headerRow}>
            <span className={styles.pid}>{pipeline.data.id}</span>
            <span className={styles.badge}>{pipeline.data.service}</span>
            <span className={styles.badge}>{pipeline.data.env}</span>
            <span className={`${styles.badge} ${styles.statusBadge}`}>
              {pipeline.data.status} · {pipeline.data.stage}
            </span>
            {pipeline.data.version ? (
              <span className={styles.badge}>v{pipeline.data.version}</span>
            ) : null}
          </div>

          <h2 className={styles.sectionTitle}>Gates</h2>
          {pipeline.data.gates.length === 0 ? (
            <p className={styles.hint}>No gates.</p>
          ) : (
            <ul className={styles.gateList}>
              {pipeline.data.gates.map((g) => (
                <li key={`${g.stage}/${g.name}`} className={styles.gate}>
                  <span className={`${styles.gateStatus} ${gateClass(g.status)}`}>
                    {g.status}
                  </span>
                  <span className={styles.gateName}>{g.name}</span>
                  <span className={styles.gateStage}>{g.stage}</span>
                  {g.evidence ? <span className={styles.evidence}>{g.evidence}</span> : null}
                </li>
              ))}
            </ul>
          )}

          <h2 className={styles.sectionTitle}>History</h2>
          {pipeline.data.history.length === 0 ? (
            <p className={styles.hint}>No history yet.</p>
          ) : (
            <ol className={styles.timeline}>
              {pipeline.data.history.map((e, i) => (
                <li key={`${e.at}-${i}`} className={styles.event}>
                  <span className={styles.eventStatus}>{e.status}</span>
                  <span className={styles.eventStage}>{e.stage}</span>
                  <span className={styles.eventAt}>{e.at}</span>
                  {e.note ? <span className={styles.eventNote}>{e.note}</span> : null}
                </li>
              ))}
            </ol>
          )}
        </section>
      ) : null}
    </main>
  );
}

export default function DeployPage() {
  return (
    <Suspense fallback={<main className={styles.page}>Loading…</main>}>
      <DeployView />
    </Suspense>
  );
}
