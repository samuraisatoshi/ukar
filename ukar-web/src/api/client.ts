import { csrfHeaderFrom, UNAUTHORIZED_EVENT } from './csrf'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''
const WORKSPACE_OVERRIDE_KEY = 'ukar-workspace-override'

/**
 * Runtime workspace switch (CD-WEB-WORKSPACE-SWITCHER) — persisted in
 * localStorage so it survives reloads without needing a new production
 * build. `null`/unset falls back to the build-time VITE_UKAR_WORKSPACE_ID.
 */
export function getActiveWorkspaceOverride(): string | null {
  try {
    return localStorage.getItem(WORKSPACE_OVERRIDE_KEY)
  } catch {
    return null
  }
}

/**
 * Mission Control and the other Operar views are bound to a workspace context;
 * silently falling back to the build-time default when nothing was explicitly
 * chosen would show data for a workspace the user never picked. Gate on this.
 */
export function hasActiveWorkspaceContext(): boolean {
  return getActiveWorkspaceOverride() !== null
}

/** Setting `id` to null clears the override and restores the build-time default. */
export function setActiveWorkspaceOverride(id: string | null): void {
  try {
    if (id) localStorage.setItem(WORKSPACE_OVERRIDE_KEY, id)
    else localStorage.removeItem(WORKSPACE_OVERRIDE_KEY)
  } catch {
    /* localStorage unavailable (private window, blocked) — override just won't persist */
  }
}

/**
 * Workspace id override for tools whose backend handler does not fall back
 * to a session-bound workspace (e.g. roadmap.release-list requires it
 * explicitly, unlike kanban.epic-list/card-list) — undefined when unset.
 */
export function defaultWorkspaceId(): string | undefined {
  return getActiveWorkspaceOverride() ?? import.meta.env.VITE_UKAR_WORKSPACE_ID
}

/* Token: build-time env (dev) or window.__UKAR_TOKEN. The Go server no longer writes it into the page
 * (CD-SEC-UI-ROUTES-TOKEN-BYPASS), so off loopback the console needs a login flow first. */
export function authHeader(): Record<string, string> {
  const token =
    import.meta.env.VITE_UKAR_API_TOKEN ??
    (typeof window !== 'undefined' ? (window as unknown as Record<string, string>).__UKAR_TOKEN : undefined)
  return token ? { Authorization: `Bearer ${token}` } : {}
}

/** Backend handlers resolve workspace scope from this header, falling back to the server's boot-time default when absent. */
function workspaceHeader(): Record<string, string> {
  const override = getActiveWorkspaceOverride()
  return override ? { 'X-Ukar-Workspace': override } : {}
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: unknown,
    message?: string,
  ) {
    super(message ?? `HTTP ${status}`)
    this.name = 'ApiError'
  }
}

/** CSRF header of the console session, for each unsafe request (CD-SEC-CONSOLE-LOGIN-SESSION). */
export function csrfHeader(): Record<string, string> {
  return typeof document === 'undefined' ? {} : csrfHeaderFrom(document.cookie)
}

/** notifyUnauthorized opens the login dialog when the API answers 401. */
export function notifyUnauthorized(status: number): void {
  if (status === 401 && typeof window !== 'undefined') window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT))
}

export async function toolPost<T>(tool: string, params: Record<string, unknown> = {}): Promise<T> {
  const url = `${BASE_URL}/tools/${tool}`
  const res = await fetch(url, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...authHeader(),
      ...csrfHeader(),
      ...workspaceHeader(),
    },
    body: JSON.stringify(params),
  })

  if (!res.ok) {
    notifyUnauthorized(res.status)
    let body: unknown
    try { body = await res.json() } catch { body = await res.text() }
    throw new ApiError(res.status, body)
  }

  return res.json() as Promise<T>
}

export async function toolGet<T>(path: string, params?: Record<string, string>): Promise<T> {
  const url = new URL(`${BASE_URL}${path}`, window.location.origin)
  if (params) {
    Object.entries(params).forEach(([k, v]) => url.searchParams.set(k, v))
  }
  const res = await fetch(url.toString(), {
    headers: { ...authHeader(), ...workspaceHeader() },
  })

  if (!res.ok) {
    notifyUnauthorized(res.status)
    let body: unknown
    try { body = await res.json() } catch { body = await res.text() }
    throw new ApiError(res.status, body)
  }

  return res.json() as Promise<T>
}
