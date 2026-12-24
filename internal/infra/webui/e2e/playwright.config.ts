import { defineConfig } from '@playwright/test';

const BASE_URL = process.env['UKAR_URL'] ?? 'http://127.0.0.1:6583';

// CD-WEB-013 / regression from CD-WEB-WORKSPACE-SWITCHER: the Lit SPA's
// "Operar" routes (Mission Control, Board, Sprints, Epics, Roadmap, Explorer
// — kb-app-shell.ts's CONTEXT_GATED_ROUTES) render only an empty
// "Selecione um workspace" state until a workspace override is explicitly
// chosen via the switcher, persisted in localStorage under
// ukar-workspace-override. That shipped with no corresponding update to this
// suite, so every one of those specs silently stopped exercising real board/
// explorer content and started asserting against the empty state instead —
// most still "passed" in form (no thrown error) only where they didn't bother
// asserting on real card data. Setting it once here, as the default
// storageState every test starts with, means real content renders from the
// first navigation, the same way a real user who already picked a workspace
// experiences the app — without every spec file needing its own
// page.addInitScript. The HTMX legacy specs (board*.spec.ts, board.spec.ts)
// don't read this key at all, so they're unaffected.
const E2E_WORKSPACE = process.env['UKAR_E2E_WORKSPACE'] ?? 'UKAR';

export default defineConfig({
  testDir: '.',
  testMatch: '**/*.spec.ts',
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env['CI'],
  retries: process.env['CI'] ? 1 : 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: process.env['CI'] ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: BASE_URL,
    trace: 'on-first-retry',
    storageState: {
      cookies: [],
      origins: [
        {
          origin: new URL(BASE_URL).origin,
          localStorage: [{ name: 'ukar-workspace-override', value: E2E_WORKSPACE }],
        },
      ],
    },
  },
});
