import { toolPost } from './client'
import type { Epic, EpicStatus } from './types'

/** Wire shape of kanban.epic-list / epic-get — lowercase snake_case. */
interface EpicDTO {
  id: string
  title: string
  description?: string
  status: EpicStatus
  cards?: string[]
  created_at?: string
  started_at?: string
}

function toEpic(d: EpicDTO): Epic {
  return {
    ID: d.id,
    Title: d.title,
    Description: d.description ?? '',
    Status: d.status,
    Cards: d.cards ?? [],
    CreatedAt: d.created_at ?? '',
    StartedAt: d.started_at ?? '',
  }
}

export const EpicAPI = {
  listEpics: async (): Promise<Epic[]> => {
    const res = await toolPost<{ data?: EpicDTO[] } | EpicDTO[]>('kanban.epic-list', {})
    const list = Array.isArray(res) ? res : (res.data ?? [])
    return list.map(toEpic)
  },

  getEpic: async (id: string): Promise<Epic> =>
    toEpic(await toolPost<EpicDTO>('kanban.epic-get', { id })),
}
