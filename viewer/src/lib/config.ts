/**
 * Client-side viewer config + polling policy.
 *
 * Real-time updates are achieved with react-query polling (no Go core change).
 * The cadence lives here as a single source of truth.
 */

/** Board/deploy auto-refresh cadence, in milliseconds. */
export const BOARD_POLL_MS = 3000;

/**
 * Poll interval policy for react-query's `refetchInterval`.
 *
 * Returns the cadence while healthy, or `false` to PAUSE polling when the last
 * fetch errored — so a down ukar-core is not hammered every tick. Pure and
 * unit-testable (no React).
 */
export function pollInterval(isError: boolean, ms: number = BOARD_POLL_MS): number | false {
  return isError ? false : ms;
}

/** Human-friendly "updated Ns ago" from a react-query `dataUpdatedAt` ms epoch. */
export function updatedAgoLabel(dataUpdatedAt: number, now: number): string {
  if (dataUpdatedAt <= 0) return "never";
  const secs = Math.max(0, Math.floor((now - dataUpdatedAt) / 1000));
  if (secs < 1) return "just now";
  return `${secs}s ago`;
}
