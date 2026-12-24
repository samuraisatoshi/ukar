import { authHeader, getActiveWorkspaceOverride, notifyUnauthorized } from './client'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''

export interface ServiceHealth {
  name: string
  status: string
}

export interface HealthSummary {
  services: ServiceHealth[]
  workspace_count: number
}

/**
 * Live health summary (service status + workspace count). Transitional: consumes
 * the webui JSON endpoint directly since no /tools health endpoint exists yet —
 * the unified console is absorbing the webui surface. Swap the source later
 * without changing callers.
 */
export async function fetchHealthSummary(): Promise<HealthSummary> {
  const ws = getActiveWorkspaceOverride()
  const res = await fetch(`${BASE_URL}/ui/api/health-summary`, {
    headers: { ...authHeader(), ...(ws ? { 'X-Ukar-Workspace': ws } : {}) },
  })
  if (!res.ok) {
    notifyUnauthorized(res.status)
    throw new Error(`health-summary HTTP ${res.status}`)
  }
  return (await res.json()) as HealthSummary
}
