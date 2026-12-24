import { test, expect } from '@playwright/test'

// SPA Lit — shell load + navigation. Playwright CSS/text locators pierce the
// open shadow roots of the Lit components.
test('SPA shell loads at /web/ with Mission Control default', async ({ page }) => {
  await page.goto('/web/')
  await expect(page.locator('kb-app-shell')).toBeVisible()
  // Mission Control is the default route (topbar title + view hero both match).
  await expect(page.getByRole('heading', { name: 'Mission Control' }).first()).toBeVisible()
})

test('navigating to Board renders kb-board', async ({ page }) => {
  await page.goto('/web/')
  await page.getByRole('button', { name: 'Board', exact: true }).click()
  await expect(page).toHaveURL(/\/web\/board$/)
  await expect(page.locator('kb-board')).toBeVisible()
})
