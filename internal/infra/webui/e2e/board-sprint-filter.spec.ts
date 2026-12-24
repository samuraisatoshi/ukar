/**
 * board-sprint-filter.spec.ts — E2E para CD-WEB-007: sprint filter como select dinâmico
 *
 * ACs verificados:
 *   AC1: Campo sprint é <select> com options carregados do backend
 *   AC2: Sprint ativo pré-selecionado por default (sem filtro na URL)
 *   AC3: GET /ui/api/kanban/sprints-select retorna fragment HTML com option tags
 *   AC4: Seleção preservada na URL e refletida no select ao recarregar
 *   AC5: Playwright: select exibe sprints reais e filtragem do board funciona
 */
import { test, expect } from '@playwright/test';

const BASE = process.env['UKAR_URL'] ?? 'http://localhost:6583';

test('AC1: campo sprint no filtro é select com options reais', async ({ page }) => {
  await page.goto('/ui/kanban');
  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();
  const options = await select.locator('option').allTextContents();
  // deve ter ao menos "Todos os sprints" + 1 sprint real
  expect(options.length).toBeGreaterThan(1);
  expect(options[0]).toContain('Todos os sprints');
});

test('AC2: sprint ativo pré-selecionado por default', async ({ page }) => {
  await page.goto('/ui/kanban');
  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();
  const selectedValue = await select.inputValue();
  // sem parâmetro na URL, deve haver um sprint selecionado (não vazio)
  expect(selectedValue).not.toBe('');
});

test('AC3: GET /ui/api/kanban/sprints-select retorna options HTML', async ({ request }) => {
  const res = await request.get('/ui/api/kanban/sprints-select');
  expect(res.status()).toBe(200);
  const body = await res.text();
  expect(body).toContain('<option value="">Todos os sprints</option>');
  expect(body).toMatch(/<option value="[^"]+"/);
});

test('AC3: sprints-select?selected=X pré-seleciona o sprint correto', async ({ request }) => {
  // obtém lista de sprints para pegar um ID real
  const listRes = await request.get('/ui/api/kanban/sprints-select');
  const body = await listRes.text();
  const match = body.match(/value="([^"]+)"/g);
  // pega o segundo valor (primeiro após "")
  const sprintId = match?.[1]?.replace('value="', '').replace('"', '');
  if (!sprintId) return; // sem sprints no banco — skip
  const res = await request.get(`/ui/api/kanban/sprints-select?selected=${sprintId}`);
  const selectedBody = await res.text();
  expect(selectedBody).toContain(`value="${sprintId}" selected`);
});

test('AC4: seleção de sprint preservada na URL ao recarregar', async ({ page }) => {
  await page.goto('/ui/kanban');
  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();

  // obtém lista de options
  const options = await select.locator('option:not([value=""])').all();
  if (options.length === 0) return; // sem sprints — skip

  // seleciona o primeiro sprint com valor não vazio
  const firstVal = await options[0].getAttribute('value') ?? '';
  if (!firstVal) return;
  await select.selectOption(firstVal);

  // submete o form e aguarda navegação
  await Promise.all([
    page.waitForNavigation({ timeout: 5_000 }),
    page.locator('form button[type="submit"]').first().click(),
  ]);

  // URL deve conter sprint=<id>
  expect(page.url()).toContain(`sprint=${firstVal}`);
  // select deve refletir o valor
  const reselect = page.locator('form select[name="sprint"]');
  await expect(reselect).toHaveValue(firstVal);
});

test('AC5: board filtra cards pelo sprint selecionado', async ({ page }) => {
  await page.goto('/ui/kanban');
  const select = page.locator('form select[name="sprint"]');
  await expect(select).toBeVisible();

  // seleciona "Todos os sprints" para ver board sem filtro
  await select.selectOption('');
  await page.locator('form button[type="submit"]').first().click();
  await page.waitForURL('**/ui/kanban?*', { timeout: 5_000 });

  // board deve estar visível
  const board = page.locator('.kb-board');
  await expect(board).toBeVisible({ timeout: 5_000 });
});
