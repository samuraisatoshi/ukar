/**
 * Deploy page e2e — render + error states (CD-096 acceptance: board + deploy).
 *
 * The deploy page auto-submits when linked with ?id=, querying the BFF
 * `deploy.pipeline` (which fans out to deploy.pipeline-status + deploy.gate-list
 * on the stub core).
 */

import { test, expect } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";
import { STUB_URL, SECRET_SENTINEL } from "./constants";

async function setMode(request: APIRequestContext, mode: "ok" | "error"): Promise<void> {
  const res = await request.post(`${STUB_URL}/__control`, { data: { mode } });
  expect(res.ok()).toBeTruthy();
}

test.beforeEach(async ({ request }) => {
  await setMode(request, "ok");
});

test("deploy page renders pipeline detail from stub data", async ({ page }) => {
  await page.goto("/deploy?id=pl-001");

  const detail = page.getByRole("region", { name: "Pipeline detail" });
  await expect(detail).toBeVisible();

  await expect(page.getByText("pl-001")).toBeVisible();
  await expect(page.getByText("ukar-core")).toBeVisible();
  await expect(page.getByText("staging")).toBeVisible();
  await expect(page.getByText("unit-tests")).toBeVisible();

  // Secret-bearing core field must not survive the DTO mapping.
  const html = await page.content();
  expect(html).not.toContain(SECRET_SENTINEL);
});

test("deploy 5xx shows the error alert and not a faked pipeline", async ({ page, request }) => {
  await setMode(request, "error");
  await page.goto("/deploy?id=pl-001");

  // Scope to OUR alert: Next injects an empty role="alert" route-announcer.
  const alert = page.getByRole("alert").filter({ hasText: "Pipeline unavailable" });
  await expect(alert).toBeVisible();

  await expect(page.getByRole("region", { name: "Pipeline detail" })).toHaveCount(0);
});
