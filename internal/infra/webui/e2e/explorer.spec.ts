import { test, expect } from '@playwright/test'

// kb-explorer (CD-WEB-HIERARCHICAL-NAV-VIEWER) — Miller-columns navigator
// replacing the isolated board/epics/roadmap/sprints views. Covers the 4
// scenarios required by the card's acceptance criteria: drill-down across 3
// levels, switching entry mode, opening a doc, and reaching an orphan bucket.

test('Explorer loads with Roadmap mode and a Releases column', async ({ page }) => {
  await page.goto('/web/explorer')
  await expect(page.locator('kb-explorer')).toBeVisible()
  await expect(page.locator('.col-label', { hasText: 'Releases' })).toBeVisible()
})

test('switching to Sprints mode shows a Sprints column', async ({ page }) => {
  await page.goto('/web/explorer')
  await page.locator('.mode-btn', { hasText: 'Sprints' }).click()
  await expect(page.locator('.col-label', { hasText: 'Sprints' })).toBeVisible()
  await expect(page.locator('.hint', { hasText: 'Sprint → Card → Card-Task' })).toBeVisible()
})

test('drill-down across 3 levels: Sprint → Card → Card-Task', async ({ page }) => {
  await page.goto('/web/explorer')
  await page.locator('.mode-btn', { hasText: 'Sprints' }).click()

  const sprintWithCards = page.locator('.col').first().locator('.row:has(.row-chevron)').first()
  await expect(sprintWithCards).toBeVisible()
  await sprintWithCards.click()
  await expect(page.locator('.col-label', { hasText: 'Cards' })).toBeVisible()

  const firstCard = page.locator('.col').nth(1).locator('.row').first()
  await firstCard.click()
  await expect(page.locator('.col-label', { hasText: 'Card-Tasks' })).toBeVisible()

  // Selecting the card also populates the full-width detail panel below.
  await expect(page.locator('.detail .stat').first()).toBeVisible()
  await expect(page.locator('.crumbs')).toContainText('Sprints')
})

test('orphan bucket (Sem sprint) is reachable and flagged as synthetic', async ({ page }) => {
  await page.goto('/web/explorer')
  await page.locator('.mode-btn', { hasText: 'Sprints' }).click()

  const bucket = page.locator('.row.unlinked', { hasText: '(Sem sprint)' })
  await expect(bucket).toBeVisible()
  await bucket.click()
  await expect(page.locator('.unlinked-warning')).toBeVisible()
})

test('opening a Workspace KB entry (doc) loads its full problem/solution text', async ({ page }) => {
  await page.goto('/web/explorer')
  await page.locator('.mode-btn', { hasText: 'Workspace KB' }).click()

  const firstEntry = page.locator('.col').first().locator('.row').first()
  await expect(firstEntry).toBeVisible()
  await firstEntry.click()

  // "Solução" only renders once workspace.kb-get resolves the full text.
  await expect(page.locator('.col-label', { hasText: 'Solução' })).toBeVisible({ timeout: 10_000 })
})

test('no network errors in console on the Explorer', async ({ page }) => {
  const errors: string[] = []
  page.on('console', msg => {
    if (msg.type() === 'error') errors.push(msg.text())
  })
  page.on('pageerror', err => errors.push(err.message))

  await page.goto('/web/explorer')
  await expect(page.locator('kb-explorer')).toBeVisible()
  await page.waitForTimeout(1500)

  const real = errors.filter(e => !/favicon/i.test(e))
  expect(real, `unexpected console errors: ${real.join(' | ')}`).toHaveLength(0)
})
