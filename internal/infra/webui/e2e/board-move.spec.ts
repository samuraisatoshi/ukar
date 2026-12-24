/**
 * board-move.spec.ts — E2E para CD-WEB-005: mover card via modal HTMX
 *
 * ACs verificados:
 *   AC1: modal exibe select com status válidos
 *   AC2: PATCH /ui/api/kanban/cards/{id}/status retorna 200
 *   AC3: modal fecha e board refresha após move
 *   AC4: status inválido retorna 400 com erro visível
 *   AC5: Playwright — abrir modal de card, mover backlog→grooming, confirmar coluna
 */
import { test, expect } from '@playwright/test';

const BASE = process.env['UKAR_URL'] ?? 'http://localhost:6583';
const TEST_CARD = 'CD-WEB-006'; // backlog card safe to move

test('AC1: modal exibe select com status válidos', async ({ page }) => {
  await page.goto('/ui/kanban');
  const card = page.locator(`.kb-card:has(.kb-card-id:text("${TEST_CARD}"))`).first();
  await card.click();
  const modal = page.locator('#card-modal-container .ukar-modal');
  await expect(modal).toBeVisible();
  const select = modal.locator('select[name="status"]');
  await expect(select).toBeVisible();
  const options = await select.locator('option').allTextContents();
  expect(options).toContain('backlog');
  expect(options).toContain('grooming');
  expect(options).toContain('doing');
  expect(options).toContain('done');
});

test('AC2: PATCH /ui/api/kanban/cards/{id}/status retorna 200', async ({ request }) => {
  const res = await request.patch(`/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'grooming' },
  });
  expect(res.status()).toBe(200);
  expect(res.headers()['hx-trigger']).toBe('boardRefresh');
  // restaura
  await request.patch(`/ui/api/kanban/cards/${TEST_CARD}/status`, { form: { status: 'backlog' } });
});

test('AC4: status inválido retorna 400 com erro no body', async ({ request }) => {
  const res = await request.patch(`/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'nao-existe' },
  });
  expect(res.status()).toBe(400);
  const body = await res.text();
  expect(body).toContain('move-error');
});

test('AC3+AC5: abrir modal, mover card, confirmar coluna no board', async ({ page }) => {
  // Garante card em backlog
  await page.request.patch(`${BASE}/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'backlog' },
  });

  // Navigate with sprint=SP-WEB-02 so hx-get polls also use this sprint (CD-WEB-006 belongs to it).
  await page.goto('/ui/kanban?sprint=SP-WEB-02');
  const card = page.locator(`.kb-card:has(.kb-card-id:text("${TEST_CARD}"))`).first();
  await card.click();

  const modal = page.locator('#card-modal-container .ukar-modal');
  await expect(modal).toBeVisible();

  // Seleciona grooming e submete
  await modal.locator('select[name="status"]').selectOption('grooming');
  const boardRefresh = page.waitForRequest(
    req => req.url().includes('/ui/api/kanban/board') && req.method() === 'GET',
    { timeout: 15_000 },
  );
  await modal.locator('button[type="submit"]').click();

  // Modal some
  await expect(modal).not.toBeVisible({ timeout: 3_000 });
  // Board refresha
  await boardRefresh;

  // Card aparece na coluna Grooming
  const groomingCol = page.locator('.kb-col:has(.kb-col-label:text("Grooming"))');
  await expect(groomingCol.locator(`.kb-card-id:text("${TEST_CARD}")`)).toBeVisible({ timeout: 15_000 });

  // Restaura
  await page.request.patch(`${BASE}/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'backlog' },
  });
});
