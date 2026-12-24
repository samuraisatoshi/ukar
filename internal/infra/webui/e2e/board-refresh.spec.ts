/**
 * board-refresh.spec.ts — E2E para CD-WEB-008: auto-refresh após API move
 *
 * Fluxo: mover card via API direta → aguardar HTMX poll (≤15s) →
 *        confirmar atualização visual via page.waitForFunction(timeout=15000ms).
 * Regressão de CD-WEB-004 (auto-refresh) + CD-WEB-005 (PATCH endpoint).
 */
import { test, expect } from '@playwright/test';

const BASE = process.env['UKAR_URL'] ?? 'http://127.0.0.1:6583';
const TEST_CARD = 'CD-WEB-006';

test.beforeEach(async ({ request }) => {
  await request.patch(`${BASE}/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'backlog' },
  });
});

test.afterEach(async ({ request }) => {
  await request.patch(`${BASE}/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'backlog' },
  });
});

test('API move → board auto-refresh reflete nova coluna em ≤15s', async ({ page, request }) => {
  // Navigate with sprint=SP-WEB-02 so the hx-get URL polls with the same sprint.
  // CD-WEB-006 belongs to SP-WEB-02, so it appears in initial render and in HTMX polls.
  await page.goto('/ui/kanban?sprint=SP-WEB-02');

  // Aguarda card visível na coluna Backlog
  const backlogCol = page.locator('.kb-col:has(.kb-col-label:text-matches("Backlog", "i"))');
  await expect(backlogCol.locator(`.kb-card-id:text("${TEST_CARD}")`)).toBeVisible({ timeout: 5_000 });

  // Configura listener para o próximo poll ANTES da chamada API (captura poll pós-move)
  const nextPoll = page.waitForResponse(
    resp => resp.url().includes('/ui/api/kanban/board') && resp.status() === 200,
    { timeout: 15_000 },
  );

  // Move card via API direta (sem interação com UI)
  const res = await request.patch(`/ui/api/kanban/cards/${TEST_CARD}/status`, {
    form: { status: 'grooming' },
  });
  expect(res.status()).toBe(200);

  // Aguarda o próximo poll HTMX entregar o board atualizado
  await nextPoll;

  // Confirma via page.waitForFunction (timeout 15000ms) que o card está na coluna correta
  await page.waitForFunction(
    (cardId) => {
      for (const col of Array.from(document.querySelectorAll('.kb-col'))) {
        const label = col.querySelector('.kb-col-label');
        if (!label?.textContent?.toLowerCase().includes('grooming')) continue;
        for (const id of Array.from(col.querySelectorAll('.kb-card-id'))) {
          if ((id.textContent ?? '').trim() === cardId) return true;
        }
      }
      return false;
    },
    TEST_CARD,
    { timeout: 15_000 },
  );

  // Confirmação visual adicional via expect
  const groomingCol = page.locator('.kb-col:has(.kb-col-label:text("Grooming"))');
  await expect(groomingCol.locator(`.kb-card-id:text("${TEST_CARD}")`)).toBeVisible({ timeout: 5_000 });
});

test('board não faz full-page reload durante o auto-refresh', async ({ page }) => {
  const reloads: string[] = [];
  page.on('load', () => reloads.push('load'));

  await page.goto('/ui/kanban?sprint=SP-WEB-02');
  await page.waitForRequest(
    req => req.url().includes('/ui/api/kanban/board') && req.method() === 'GET',
    { timeout: 15_000 },
  );

  // Apenas a navegação inicial deve gerar um load event
  expect(reloads.length).toBe(1);
});
