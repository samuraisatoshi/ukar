/**
 * Theme control — tokens.css already defines light-mode values (via
 * prefers-color-scheme and [data-theme]) but nothing in the app ever set
 * data-theme, so the only way to see light mode was the OS preference.
 * This gives the user an explicit, persisted override.
 */
export type Theme = 'light' | 'dark' | 'system'

const STORAGE_KEY = 'ukar-theme'

export function getStoredTheme(): Theme {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    if (v === 'light' || v === 'dark' || v === 'system') return v
  } catch {
    // storage unavailable (private mode, blocked) — fall through to default
  }
  return 'system'
}

export function applyTheme(theme: Theme): void {
  const root = document.documentElement
  if (theme === 'system') {
    root.removeAttribute('data-theme')
  } else {
    root.setAttribute('data-theme', theme)
  }
}

/** Sets, persists and applies the theme; notifies listeners (e.g. other sidebar instances). */
export function setTheme(theme: Theme): void {
  applyTheme(theme)
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // storage unavailable — theme still applies for this page life
  }
  window.dispatchEvent(new CustomEvent('ukar-theme-change', { detail: { theme } }))
}

/** Call once at startup: applies the stored (or system) theme and returns it. */
export function initTheme(): Theme {
  const theme = getStoredTheme()
  applyTheme(theme)
  return theme
}
