/**
 * Playwright e2e config for the viewer.
 *
 * Two webServers are started: a dependency-free stub ukar-core (e2e/stub-core.mjs)
 * and the Next viewer built and served with UKAR_CORE_URL pointed at the stub.
 * No real ukar-core is involved. The stub has a control plane so specs can flip
 * it between healthy and 5xx to exercise the error / paused-polling states.
 *
 * Tests run with a single worker (workers: 1, not parallel) because the stub is
 * a shared singleton whose mode is mutated per test — parallel workers would
 * race on that mode.
 */

import { defineConfig } from "@playwright/test";
import { STUB_PORT, STUB_URL, VIEWER_PORT, VIEWER_URL } from "./e2e/constants";

const isCI = !!process.env["CI"];

export default defineConfig({
  testDir: "./e2e",
  testMatch: "**/*.spec.ts",
  fullyParallel: false,
  workers: 1,
  forbidOnly: isCI,
  retries: isCI ? 1 : 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: isCI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: VIEWER_URL,
    trace: "on-first-retry",
  },
  webServer: [
    {
      command: "node ./e2e/stub-core.mjs",
      port: STUB_PORT,
      env: { STUB_PORT: String(STUB_PORT) },
      reuseExistingServer: !isCI,
      timeout: 30_000,
    },
    {
      // Build once, then serve the production output on a fixed port with the
      // BFF pointed at the stub. `npm run start -- -p` forwards the port to next.
      command: `npm run build && npm run start -- -p ${VIEWER_PORT}`,
      url: VIEWER_URL,
      env: { UKAR_CORE_URL: STUB_URL, PORT: String(VIEWER_PORT) },
      reuseExistingServer: !isCI,
      timeout: 180_000,
    },
  ],
});
