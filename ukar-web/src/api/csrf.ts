/**
 * Console session CSRF (CD-SEC-CONSOLE-LOGIN-SESSION). The server sets the readable cookie __Host-ukar_csrf at
 * login. The SPA sends its value back in X-Ukar-CSRF on each unsafe request that the session cookie authenticates.
 * Pure functions: no DOM, no Vite env, so `node --test` runs the tests with no extra dependency.
 */
export const CSRF_COOKIE = '__Host-ukar_csrf'
export const CSRF_HEADER = 'X-Ukar-CSRF'
/** The SPA sends this window event when the API answers 401, so the login dialog opens. */
export const UNAUTHORIZED_EVENT = 'ukar:unauthorized'

/** readCookie gives the value of cookie `name` in a document.cookie string, or undefined. */
export function readCookie(cookies: string, name: string): string | undefined {
  for (const part of cookies.split(';')) {
    const eq = part.indexOf('=')
    if (eq < 0) continue
    if (part.slice(0, eq).trim() === name) return decodeURIComponent(part.slice(eq + 1).trim())
  }
  return undefined
}

/** csrfHeaderFrom gives the CSRF header for a document.cookie string, or no header when no session exists. */
export function csrfHeaderFrom(cookies: string): Record<string, string> {
  const value = readCookie(cookies, CSRF_COOKIE)
  return value ? { [CSRF_HEADER]: value } : {}
}
