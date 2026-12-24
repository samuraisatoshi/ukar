/**
 * playwright.pty.config.ts — E2E config para PTY web UI (CD-WEB-003)
 *
 * Requer ukar-core rodando em UKAR_URL (default: http://localhost:6583).
 * Executar do root do projeto:
 *   cd viewer && npx playwright test --config=playwright.pty.config.ts
 */
import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: '../internal/infra/webui/e2e',
  testMatch: '**/*.spec.ts',
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: 'list',
  use: {
    baseURL: process.env['UKAR_URL'] ?? 'http://localhost:6583',
    trace: 'on-first-retry',
  },
});

