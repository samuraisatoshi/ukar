"use client";

/**
 * Read-only live board page.
 *
 * Queries the BFF `board.view` via tRPC/react-query and renders one column per
 * board status with its cards. Loading and error states are explicit: an
 * ukar-core failure surfaces the core's message — never a blank page and never
 * a faked empty board.
 */

import { trpc } from "@/lib/trpc";
import { BOARD_POLL_MS, updatedAgoLabel } from "@/lib/config";
import styles from "./board.module.css";

export default function HomePage() {
  const board = trpc.board.view.useQuery(
    { includeDone: false },
    {
      // Poll while healthy; pause when the last fetch errored so a down
      // ukar-core is not hammered every tick.
      refetchInterval: (query) =>
        query.state.status === "error" ? false : BOARD_POLL_MS,
    },
  );

  return (
    <main className={styles.page}>
      <div className={styles.header}>
        <h1>Ukar Board</h1>
        {board.data ? (
          <span className={styles.workspace}>{board.data.workspace}</span>
        ) : null}
        <span className={styles.live} style={{ marginLeft: "auto" }}>
          {board.isFetching
            ? "refreshing…"
            : board.isError
              ? "paused"
              : `live · updated ${updatedAgoLabel(board.dataUpdatedAt, Date.now())}`}
        </span>
        <button
          type="button"
          className={styles.refresh}
          onClick={() => board.refetch()}
          disabled={board.isFetching}
        >
          Refresh
        </button>
      </div>

      {board.isPending ? (
        <p className={`${styles.status} ${styles.loading}`}>Loading board…</p>
      ) : null}

      {board.isError ? (
        <div className={`${styles.status} ${styles.error}`} role="alert">
          <strong>ukar-core unavailable.</strong> {board.error.message}
        </div>
      ) : null}

      {board.data ? (
        <section className={styles.board} aria-label="Kanban board">
          {board.data.columns.map((col) => {
            const exceeded = col.limit > 0 && col.count > col.limit;
            return (
              <div key={col.status} className={styles.column}>
                <div className={styles.columnHead}>
                  <span>{col.title}</span>
                  <span
                    className={`${styles.wip} ${exceeded ? styles.wipExceeded : ""}`}
                  >
                    {col.count}
                    {col.limit > 0 ? `/${col.limit}` : ""}
                  </span>
                </div>

                {col.cards.length === 0 ? (
                  <p className={styles.empty}>No cards</p>
                ) : (
                  <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
                    {col.cards.map((card) => (
                      <li key={card.id} className={styles.card}>
                        <div className={styles.cardId}>{card.id}</div>
                        <div className={styles.cardTitle}>{card.title}</div>
                        <div className={styles.badges}>
                          {card.priority ? (
                            <span className={styles.badge}>{card.priority}</span>
                          ) : null}
                          {card.epicId ? (
                            <span className={styles.badge}>{card.epicId}</span>
                          ) : null}
                          {card.sprintId ? (
                            <span className={styles.badge}>{card.sprintId}</span>
                          ) : null}
                          {card.agent ? (
                            <span className={styles.badge}>@{card.agent}</span>
                          ) : null}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            );
          })}
        </section>
      ) : null}
    </main>
  );
}
