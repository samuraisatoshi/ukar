/**
 * Board page e2e — the four reliability behaviours from CD-096.
 *
 * Runs against the stub ukar-core (e2e/stub-core.mjs). Each test sets the stub
 * mode via its control plane, then drives the real Next app + tRPC BFF.
 */

import { test, expect } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";
import { STUB_URL, SECRET_SENTINEL } from "./constants";

/** Flip the shared stub between healthy ("ok") and failing ("error"). */
async function setMode(request: APIRequestContext, mode: "ok" | "error"): Promise<void> {
  const res = await request.post(`${STUB_URL}/__control`, { data: { mode } });
  expect(res.ok()).toBeTruthy();
}

test.beforeEach(async ({ request }) => {
  // Default every test to a healthy core; error tests opt in explicitly.
  await setMode(request, "ok");
});

test("board renders columns and cards from stub data", async ({ page }) => {
  await page.goto("/");

  // The board section only renders on real data — never a faked skeleton.
  const board = page.getByRole("region", { name: "Kanban board" });
  await expect(board).toBeVisible();

  await expect(page.getByText("To Do")).toBeVisible();
  await expect(page.getByText("Doing")).toBeVisible();
  await expect(page.getByText("Done")).toBeVisible();

  // Cards from the stub payload.
  await expect(page.getByText("CD-101")).toBeVisible();
  await expect(page.getByText("Wire the board")).toBeVisible();
  await expect(page.getByText("CD-102")).toBeVisible();

  // Workspace label proves the data came from the core, not a constant.
  await expect(page.getByText("ukar-e2e")).toBeVisible();

  // Healthy state shows a "live" indicator, not "paused".
  await expect(page.getByText(/live ·/)).toBeVisible();
});

test("core 5xx shows the error alert and not a faked board", async ({ page, request }) => {
  await setMode(request, "error");
  await page.goto("/");

  // Scope to OUR alert: Next injects an empty role="alert" route-announcer.
  const alert = page.getByRole("alert").filter({ hasText: "ukar-core unavailable" });
  await expect(alert).toBeVisible();
  // The core's own (sanitised) message is surfaced, not invented.
  await expect(alert).toContainText("forced failure");

  // Critically: no board is rendered — a down core must not yield a faked or
  // blank board section.
  await expect(page.getByRole("region", { name: "Kanban board" })).toHaveCount(0);
  await expect(page.getByText("CD-101")).toHaveCount(0);
});

test("polling pauses on error (live indicator shows paused)", async ({ page, request }) => {
  await setMode(request, "error");
  await page.goto("/");

  // page.tsx renders "paused" once the query has errored and is not refetching;
  // refetchInterval returns false on error so polling does not resume.
  await expect(page.getByText("paused")).toBeVisible();
  await expect(page.getByText(/live ·/)).toHaveCount(0);
});

test("no secret/token string leaks into the page DOM", async ({ page }) => {
  await page.goto("/");
  // Wait until the board has actually rendered before snapshotting the DOM.
  await expect(page.getByText("CD-101")).toBeVisible();

  const html = await page.content();
  expect(html).not.toContain(SECRET_SENTINEL);
  // Defence in depth: no secret-key prefix at all.
  expect(html).not.toContain("ukar-sk-");
});
