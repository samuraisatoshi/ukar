import { test, expect } from '@playwright/test'

// Cards render (grouped by status), clicking one selects it, and the inline
// detail panel (kb-card-detail, CD-WEB-023) opens showing the SAME card's
// real ID/title — not just that something got selected.
//
// The real custom element is kb-board-card (renamed from kb-card by the
// CD-WEB-022 board redesign, commit 3ab334f2) — this spec used to assert
// against the old, now-nonexistent tag name and always failed silently past
// the first locator wait.
test('board renders cards and clicking opens the matching card detail', async ({ page }) => {
  await page.goto('/web/board')
  const firstCard = page.locator('kb-board-card').first()
  await expect(firstCard).toBeVisible()

  const cardId = (await firstCard.locator('.cid').innerText()).trim()
  const cardTitle = (await firstCard.locator('.ct').innerText()).trim()

  await firstCard.click()
  await expect(page.locator('kb-board-card[selected]')).toHaveCount(1)

  const detail = page.locator('kb-card-detail')
  await expect(detail.locator('.dp-id')).toHaveText(cardId)
  await expect(detail.locator('h3')).toHaveText(cardTitle)
})

// No functional network errors (CSP violations, 401, 404) surface in the
// console. A missing favicon is cosmetic and explicitly excluded.
test('no network errors in console on the board', async ({ page }) => {
  const errors: string[] = []
  page.on('console', msg => {
    if (msg.type() === 'error') errors.push(msg.text())
  })
  page.on('pageerror', err => errors.push(err.message))

  await page.goto('/web/board')
  await expect(page.locator('kb-board')).toBeVisible()
  await page.waitForTimeout(1500)

  const real = errors.filter(e => !/favicon/i.test(e))
  expect(real, `unexpected console errors: ${real.join(' | ')}`).toHaveLength(0)
})
