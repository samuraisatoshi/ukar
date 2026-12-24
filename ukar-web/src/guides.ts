/**
 * Help pages that ukar-core serves as static HTML outside the console router.
 * The targets must equal the guide routes registered by the Go core; a Go test
 * (internal/infra/webui/guides_nav_links_test.go) reads this file and fails on drift.
 */
export interface GuideLink {
  href: string
  label: string
  sub: string
}

export const GUIDE_LINKS: readonly GuideLink[] = [
  { href: '/web/guides/quick-setup-guide.html', label: 'Quick guide', sub: 'step-by-step installation' },
  { href: '/web/guides/full-detailed-guide.html', label: 'Full guide', sub: 'complete tool reference' },
]
