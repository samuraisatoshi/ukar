import { toolGet, toolPost, defaultWorkspaceId } from './client'
import type { Workspace } from './types'

/** Slim summary from workspace.kb-list — full problem/solution need workspace.kb-get. */
export interface KBSummary {
  id: string
  problemExcerpt: string
  status: string
}

export interface KBEntry {
  id: string
  problem: string
  solution: string
  tags: string[]
  status: string
  confidence: number
}

export interface Tip {
  id: string
  category: string
  content: string
}

interface KBListDTO {
  count: number
  items: { id: string; problem_excerpt: string; status: string }[]
}

interface KBGetDTO {
  id: string
  problem: string
  solution: string
  tags?: string[]
  status: string
  confidence?: number
}

interface TipDTO {
  id: string
  category: string
  content: string
}

export const WorkspaceAPI = {
  /** workspace.list is GET-only — confirmed, POST returns Method Not Allowed. */
  list: async (): Promise<Workspace[]> => {
    const res = await toolGet<{ workspaces?: Workspace[] }>('/tools/workspace.list')
    return res.workspaces ?? []
  },

  listKB: async (workspaceId?: string): Promise<KBSummary[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolPost<KBListDTO>('workspace.kb-list', wid ? { workspace_id: wid } : {})
    return (res.items ?? []).map(i => ({ id: i.id, problemExcerpt: i.problem_excerpt, status: i.status }))
  },

  getKB: async (id: string, workspaceId?: string): Promise<KBEntry> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const d = await toolPost<KBGetDTO>('workspace.kb-get', { kb_id: id, ...(wid ? { workspace_id: wid } : {}) })
    return { id: d.id, problem: d.problem, solution: d.solution, tags: d.tags ?? [], status: d.status, confidence: d.confidence ?? 0 }
  },

  listTips: async (workspaceId?: string): Promise<Tip[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolPost<TipDTO[]>('workspace.tip-list', wid ? { workspace_id: wid } : {})
    return (res ?? []).map(t => ({ id: t.id, category: t.category, content: t.content }))
  },
}
