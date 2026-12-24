import { toolPost } from './client'
import type { Sprint, SprintStatus } from './types'

/** Wire shape of kanban.sprint-list / sprint-get — lowercase snake_case. */
interface SprintDTO {
  id: string
  name: string
  goal: string
  status: SprintStatus
  velocity_planned: number
  velocity_actual: number
  created_at: string
  started_at: string
  closed_at: string
}

/** Anti-corruption map: lowercase API DTO → uppercase domain Sprint. */
function toSprint(d: SprintDTO): Sprint {
  return {
    ID: d.id,
    Name: d.name,
    Goal: d.goal,
    Status: d.status,
    VelocityPlanned: d.velocity_planned,
    VelocityActual: d.velocity_actual,
    CreatedAt: d.created_at,
    StartedAt: d.started_at,
    ClosedAt: d.closed_at,
  }
}

export interface SprintPageOptions {
  status?: SprintStatus
  /** Case-insensitive substring match on name or ID, evaluated server-side. */
  q?: string
  limit?: number
  offset?: number
}

export interface SprintPage {
  items: Sprint[]
  total: number
}

export const SprintAPI = {
  listSprints: async (): Promise<Sprint[]> =>
    (await toolPost<SprintDTO[]>('kanban.sprint-list', {})).map(toSprint),

  /**
   * Server-side paginated/filtered listing — the web app must never pull the
   * whole sprint table (627 rows in this workspace) just to show a page of
   * 20 (CD-WEB-SPRINTS-PAGE-FILTER-REDESIGN). Passing any of status/limit/
   * offset switches the backend response to {items,total}; omitting all
   * three would fall back to the bare-array shape instead, so this always
   * sends at least `limit` to stay on the paginated path.
   */
  listSprintsPage: async (opts: SprintPageOptions): Promise<SprintPage> => {
    const res = await toolPost<{ items: SprintDTO[]; total: number }>('kanban.sprint-list', { ...opts })
    return { items: res.items.map(toSprint), total: res.total }
  },

  getSprint: async (id: string): Promise<Sprint> =>
    toSprint(await toolPost<SprintDTO>('kanban.sprint-get', { id })),

  getActiveSprint: async (): Promise<Sprint | null> => {
    const { items } = await SprintAPI.listSprintsPage({ status: 'active', limit: 1 })
    return items[0] ?? null
  },
}
