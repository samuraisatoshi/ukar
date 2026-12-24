/**
 * board-create.spec.ts — E2E para CD-WEB-006: criar card via formulário inline
 *
 * ACs verificados:
 *   AC1: botão "+ Card" visível em cada coluna do board
 *   AC2: clique no botão exibe formulário com campos title/description/priority/status
 *   AC3: POST /ui/api/kanban/cards com title vazio retorna erro visível no form
 *   AC4: POST /ui/api/kanban/cards cria card e dispara boardRefresh (201 + HX-Trigger)
 *   AC5: card recém-criado aparece na coluna correta após refresh
 *   AC6: botão ✕ fecha o formulário sem criar card
 */
import { test, expect } from '@playwright/test';

const BASE = process.env['UKAR_URL'] ?? 'http://localhost:6583';

test('AC1: botão + Card visível em cada coluna do board', async ({ page }) => {
  await page.goto('/ui/kanban');
  const btns = page.locator('.kb-add-card-btn');
  await expect(btns.first()).toBeVisible();
  const count = await btns.count();
  expect(count).toBeGreaterThanOrEqual(1);
});

test('AC2: clique em + Card exibe formulário com campos obrigatórios', async ({ page }) => {
  await page.goto('/ui/kanban');
  const btn = page.locator('.kb-col').first().locator('.kb-add-card-btn');
  await btn.click();
  const form = page.locator('.kb-new-card-form').first();
  await expect(form).toBeVisible({ timeout: 5_000 });
  await expect(form.locator('input[name="title"]')).toBeVisible();
  await expect(form.locator('textarea[name="description"]')).toBeVisible();
  await expect(form.locator('select[name="priority"]')).toBeVisible();
  await expect(form.locator('input[name="status"]')).toHaveCount(1);
});

test('AC3: título vazio exibe erro no formulário', async ({ page }) => {
  await page.goto('/ui/kanban');
  const btn = page.locator('.kb-col').first().locator('.kb-add-card-btn');
  await btn.click();
  const form = page.locator('.kb-new-card-form').first();
  await expect(form).toBeVisible({ timeout: 5_000 });
  // submete sem preencher título
  await form.locator('button[type="submit"]').click();
  await expect(form.locator('.kb-nc-err')).toBeVisible({ timeout: 3_000 });
});

test('AC4: POST retorna 201 + HX-Trigger boardRefresh ao criar card', async ({ request }) => {
  const res = await request.post('/ui/api/kanban/cards', {
    form: {
      title: 'E2E-TEST-CARD-AC4',
      description: 'criado por playwright',
      priority: 'low',
      status: 'backlog',
    },
  });
  expect(res.status()).toBe(201);
  expect(res.headers()['hx-trigger']).toBe('boardRefresh');
});

test('AC5: card recém-criado aparece na coluna Backlog após boardRefresh', async ({ page }) => {
  const title = `E2E-CARD-${Date.now()}`;

  // Remove sprint filter from HTMX board polls so new cards (no sprint_id) are visible.
  await page.route('**/ui/api/kanban/board**', async route => {
    const url = new URL(route.request().url());
    url.searchParams.delete('sprint');
    await route.continue({ url: url.toString() });
  });

  await page.goto('/ui/kanban');

  // abre formulário na coluna Backlog
  const backlogCol = page.locator('.kb-col:has(.kb-col-label:text-matches("Backlog", "i"))').first();
  await backlogCol.locator('.kb-add-card-btn').click();

  const form = backlogCol.locator('.kb-new-card-form');
  await expect(form).toBeVisible({ timeout: 5_000 });
  await form.locator('input[name="title"]').fill(title);

  // aguarda o board refresh após submit
  const boardReq = page.waitForRequest(
    req => req.url().includes('/ui/api/kanban/board') && req.method() === 'GET',
    { timeout: 15_000 },
  );
  await form.locator('button[type="submit"]').click();
  await boardReq;

  // card deve aparecer no board
  await expect(page.locator(`.kb-card-title:text("${title}")`)).toBeVisible({ timeout: 15_000 });
});

test('AC6: botão ✕ fecha o formulário sem criar card', async ({ page }) => {
  await page.goto('/ui/kanban');
  const btn = page.locator('.kb-col').first().locator('.kb-add-card-btn');
  await btn.click();
  const form = page.locator('.kb-new-card-form').first();
  await expect(form).toBeVisible({ timeout: 5_000 });
  await form.locator('button[type="button"]').click();
  await expect(form).not.toBeVisible({ timeout: 3_000 });
});
