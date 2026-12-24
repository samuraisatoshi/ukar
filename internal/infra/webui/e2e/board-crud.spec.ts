/**
 * board-crud.spec.ts — E2E para CD-WEB-008: CRUD cycle integrado
 *
 * Fluxo: criar card via form → ver na coluna backlog → abrir modal
 *         → mover para grooming → confirmar coluna
 * Regressão de CD-WEB-005/006.
 */
import { test, expect } from '@playwright/test';

test.describe('board-crud: ciclo CRUD integrado', () => {
  test('cria card, abre modal, move para grooming', async ({ page }) => {
    const title = `E2E-CRUD-${Date.now()}`;

    // Rewrite HTMX board poll requests to remove sprint filter so newly created
    // cards (without sprint_id) are visible after the boardRefresh event fires.
    await page.route('**/ui/api/kanban/board**', async route => {
      const url = new URL(route.request().url());
      url.searchParams.delete('sprint');
      await route.continue({ url: url.toString() });
    });

    await page.goto('/ui/kanban');

    // abre formulário na coluna Backlog
    const backlogCol = page
      .locator('.kb-col:has(.kb-col-label:text-matches("Backlog", "i"))')
      .first();
    await backlogCol.locator('.kb-add-card-btn').click();

    const form = backlogCol.locator('.kb-new-card-form');
    await expect(form).toBeVisible({ timeout: 5_000 });
    await form.locator('input[name="title"]').fill(title);

    // aguarda board refresh (response aplicada ao DOM)
    const afterCreate = page.waitForResponse(
      resp => resp.url().includes('/ui/api/kanban/board') && resp.status() === 200,
      { timeout: 15_000 },
    );
    await form.locator('button[type="submit"]').click();
    await afterCreate;

    // card visível na coluna Backlog — usa filter({ hasText }) compatível com Playwright
    const titleEl = page.locator('.kb-card-title').filter({ hasText: title });
    await expect(titleEl).toBeVisible({ timeout: 15_000 });
    await expect(
      backlogCol.locator('.kb-card-title').filter({ hasText: title }),
    ).toBeVisible();

    // abre modal — clica no kb-card pai do título
    const card = page
      .locator('.kb-card')
      .filter({ has: page.locator('.kb-card-title').filter({ hasText: title }) });
    await card.click();
    const modal = page.locator('#card-modal-container .ukar-modal');
    await expect(modal).toBeVisible({ timeout: 5_000 });
    await expect(modal.locator('select[name="status"]')).toBeVisible();

    // move para grooming
    await modal.locator('select[name="status"]').selectOption('grooming');
    const afterMove = page.waitForResponse(
      resp => resp.url().includes('/ui/api/kanban/board') && resp.status() === 200,
      { timeout: 15_000 },
    );
    await modal.locator('button[type="submit"]').click();
    await expect(modal).not.toBeVisible({ timeout: 3_000 });
    await afterMove;

    // card na coluna Grooming
    const groomingCol = page.locator('.kb-col:has(.kb-col-label:text("Grooming"))');
    await expect(
      groomingCol.locator('.kb-card-title').filter({ hasText: title }),
    ).toBeVisible({ timeout: 15_000 });
  });

  test('título vazio exibe erro e não navega', async ({ page }) => {
    await page.route('**/ui/api/kanban/board**', async route => {
      const url = new URL(route.request().url());
      url.searchParams.delete('sprint');
      await route.continue({ url: url.toString() });
    });
    await page.goto('/ui/kanban');

    const btn = page.locator('.kb-col').first().locator('.kb-add-card-btn');
    await btn.click();
    const form = page.locator('.kb-new-card-form').first();
    await expect(form).toBeVisible({ timeout: 5_000 });

    const navEvents: string[] = [];
    page.on('framenavigated', () => navEvents.push('nav'));

    // submete sem preencher título
    await form.locator('button[type="submit"]').click();
    await expect(form.locator('.kb-nc-err')).toBeVisible({ timeout: 3_000 });

    // nenhuma navegação ocorreu
    expect(navEvents).toHaveLength(0);
  });
});
