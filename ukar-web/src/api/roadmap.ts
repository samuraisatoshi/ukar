import { toolPost, defaultWorkspaceId } from './client'
import type { RoadmapRelease, RoadmapItem } from './types'

/** Wire shape of roadmap.release-list / release-get — lowercase snake_case, wrapped in { data, total }. */
interface ReleaseDTO {
  id: string
  workspace_id?: string
  title: string
  description?: string
  status: string
  target_date?: string
  created_at?: string
}

/** Wire shape of roadmap.item-list — epic_ids is an array: an item may link more than one epic. */
interface ItemDTO {
  id: string
  release_id: string
  title: string
  description?: string
  epic_ids?: string[]
  status: string
  priority?: number
  completed_at?: string | null
}

function toRelease(d: ReleaseDTO): RoadmapRelease {
  return {
    ID: d.id,
    Name: d.title,
    Description: d.description ?? '',
    TargetDate: d.target_date ?? '',
    Status: d.status,
    WorkspaceID: d.workspace_id ?? '',
    CreatedAt: d.created_at ?? '',
  }
}

function toItem(d: ItemDTO): RoadmapItem {
  return {
    ID: d.id,
    ReleaseID: d.release_id,
    Title: d.title,
    Description: d.description ?? '',
    EpicIDs: d.epic_ids ?? [],
    Status: d.status,
    Priority: d.priority ?? 0,
    CompletedAt: d.completed_at ?? null,
  }
}

export const RoadmapAPI = {
  listReleases: async (workspaceId?: string): Promise<RoadmapRelease[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolPost<{ data?: ReleaseDTO[] } | ReleaseDTO[]>('roadmap.release-list', wid ? { workspaceId: wid } : {})
    const list = Array.isArray(res) ? res : (res.data ?? [])
    return list.map(toRelease)
  },

  getRelease: async (id: string): Promise<RoadmapRelease> =>
    toRelease(await toolPost<ReleaseDTO>('roadmap.release-get', { id })),

  listItems: async (releaseId: string, workspaceId?: string): Promise<RoadmapItem[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolPost<{ data?: ItemDTO[] } | ItemDTO[]>('roadmap.item-list', { releaseId, ...(wid ? { workspaceId: wid } : {}) })
    const list = Array.isArray(res) ? res : (res.data ?? [])
    return list.map(toItem)
  },
}
