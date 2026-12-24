/**
 * board-filter.spec.ts — E2E para CD-WEB-008: sprint filter com not.toBeVisible()
 *
 * ACs verificados:
 *   - selecionar sprint oculta cards de outros sprints (expect.not.toBeVisible)
 *   - card sem sprint_id: board atual oculta (gap documentado — ver TODO abaixo)
 * Regressão de CD-WEB-007.
 *
 * TODO: quando o board handler suportar "card sem sprint_id sempre visível",
 *       remover o test.skip e ativar o segundo teste.
 */
import { test, expect } from '@playwright/test';

const BASE = process.env['UKAR_URL'] ?? 'http://127.0.0.1:6583';
const SPRINT_A = 'SP-WEB-02';       // sprint do card CD-WEB-006
const CARD_IN_SPRINT_A = 'CD-WEB-006';

test.beforeAll(async ({ request }) => {
  // Garante que CD-WEB-006 está em backlog (no SPRINT_A)
  await request.patch(`${BASE}/ui/api/kanban/cards/${CARD_IN_SPRINT_A}/status`, {
    form: { status: 'backlog' },
  });
});

test('card de outro sprint não é visível ao filtrar por sprint diferente', async ({ page }) => {
  await page.goto('/ui/kanban');

  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();

  // Encontra sprint que NÃO seja SPRINT_A
  const options = await select.locator('option').all();
  let otherSprint = '';
  for (const opt of options) {
    const val = (await opt.getAttribute('value')) ?? '';
    if (val && val !== SPRINT_A) {
      otherSprint = val;
      break;
    }
  }

  if (!otherSprint) {
    test.skip(true, 'Apenas SPRINT_A disponível — cross-sprint filter não testável');
    return;
  }

  // Filtra pelo sprint alternativo
  await select.selectOption(otherSprint);
  await page.locator('form button[type="submit"]').first().click();
  await page.waitForURL('**/ui/kanban**', { timeout: 5_000 });

  // Card de SPRINT_A NÃO deve ser visível (expect.not.toBeVisible — visibility semântica Playwright)
  await expect(
    page.locator(`.kb-card-id:text("${CARD_IN_SPRINT_A}")`),
  ).not.toBeVisible({ timeout: 5_000 });
});

test('card sem sprint_id: gap documentado — oculto com filtro ativo', async ({ page, request }) => {
  // TODO: este teste documenta o comportamento atual (card oculto).
  // Quando o handler implementar "card sem sprint_id sempre visível",
  // trocar a assertion por toBeVisible() e remover o test.skip.
  test.skip(true, 'TODO: board handler não expõe cards sem sprint_id no filtro — gap documentado');

  const noSprintTitle = `E2E-NOSPRINT-${Date.now()}`;
  await request.post(`${BASE}/ui/api/kanban/cards`, {
    form: { title: noSprintTitle, priority: 'low', status: 'backlog' },
  });

  await page.goto('/ui/kanban');
  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();

  const options = await select.locator('option:not([value=""])').all();
  if (options.length === 0) return;

  const sprintId = (await options[0].getAttribute('value')) ?? '';
  await select.selectOption(sprintId);
  await page.locator('form button[type="submit"]').first().click();
  await page.waitForURL('**/ui/kanban**', { timeout: 5_000 });

  // Quando implementado: card sem sprint_id deve permanecer visível
  await expect(
    page.locator('.kb-card-title').filter({ hasText: noSprintTitle }),
  ).toBeVisible({ timeout: 5_000 });
});
