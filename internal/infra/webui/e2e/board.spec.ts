/**
 * board.spec.ts — E2E smoke tests para Ukar Kanban board (CD-WEB-004)
 *
 * ACs verificados:
 *   AC1: board auto-refresh — #kb-board-wrap tem hx-trigger="every 10s"
 *   AC2: filtros preservados no polling URL
 *   AC3: indicador "Last updated: HH:MM:SS" visível
 *   AC4: hx-swap="outerHTML" no wrapper (sem scroll jump no #tab-content)
 *   AC5: board dispara GET /ui/api/kanban/board automaticamente em ≤15s
 */
import { test, expect } from '@playwright/test';

test('board tem hx-trigger="every 10s" no #kb-board-wrap', async ({ page }) => {
  await page.goto('/ui/kanban');
  const wrap = page.locator('#kb-board-wrap');
  await expect(wrap).toBeVisible();
  const trigger = await wrap.getAttribute('hx-trigger');
  expect(trigger).toContain('every 10s');
  await expect(wrap).toHaveAttribute('hx-swap', 'outerHTML');
});

test('hx-get preserva filtros workspace/sprint/epic na URL de polling', async ({ page }) => {
  await page.goto('/ui/kanban?workspace=W1&sprint=SP-1&epic=EP-1');
  const wrap = page.locator('#kb-board-wrap');
  await expect(wrap).toBeVisible();
  const hxGet = await wrap.getAttribute('hx-get');
  expect(hxGet).toContain('workspace=W1');
  expect(hxGet).toContain('sprint=SP-1');
  expect(hxGet).toContain('epic=EP-1');
});

test('indicador "Last updated: HH:MM:SS" visível no board', async ({ page }) => {
  await page.goto('/ui/kanban');
  const ts = page.locator('.kb-refresh-ts');
  await expect(ts).toBeVisible();
  const text = await ts.textContent();
  expect(text).toMatch(/Last updated: \d{2}:\d{2}:\d{2}/);
});

test('board partial retorna hx-swap="outerHTML" (sem scroll jump)', async ({ request }) => {
  const res = await request.get('/ui/api/kanban/board');
  expect(res.status()).toBe(200);
  const body = await res.text();
  expect(body).toContain('hx-swap="outerHTML"');
  expect(body).not.toContain('id="tab-content"');
});

test('board auto-refresh: GET /ui/api/kanban/board disparado em ≤15s', async ({ page }) => {
  const refreshPromise = page.waitForRequest(
    req => req.url().includes('/ui/api/kanban/board') && req.method() === 'GET',
    { timeout: 15_000 },
  );
  await page.goto('/ui/kanban');
  await refreshPromise; // aguarda o primeiro poll automático do HTMX
});
