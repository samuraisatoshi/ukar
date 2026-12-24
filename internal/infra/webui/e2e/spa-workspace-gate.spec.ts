import { test, expect } from '@playwright/test'

// Every other spec in this suite starts with a workspace override already set
// (playwright.config.ts's default storageState) so real board/explorer/etc.
// content renders. This file is the one place that intentionally starts with
// NO override, to keep the gate itself covered: if CONTEXT_GATED_ROUTES ever
// stops gating (or starts gating routes it shouldn't), this is what catches it.
test.use({ storageState: { cookies: [], origins: [] } })

test('board without an active workspace shows the empty "select a workspace" state, not real cards', async ({ page }) => {
  await page.goto('/web/board')
  await expect(page.getByText('Select a workspace')).toBeVisible()
  await expect(page.locator('kb-board-card')).toHaveCount(0)
})
