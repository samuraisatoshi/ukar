import { test, expect } from '@playwright/test'

const LABELS = ['Backlog', 'Grooming', 'Ready', 'Doing', 'Review', 'Tested', 'Done']

// The board must show exactly the 7 domain columns, in order, with no 'Closed'.
test('board shows the 7 domain columns in order', async ({ page }) => {
  await page.goto('/web/board')
  await expect(page.locator('kb-board')).toBeVisible()
  const heads = page.locator('.bcol-h')
  await expect(heads).toHaveCount(7)
  for (let i = 0; i < LABELS.length; i++) {
    await expect(heads.nth(i).locator('span').first()).toHaveText(LABELS[i])
  }
})

test('board has no Closed column', async ({ page }) => {
  await page.goto('/web/board')
  await expect(page.locator('kb-board')).toBeVisible()
  await expect(page.getByText('Closed', { exact: true })).toHaveCount(0)
})
