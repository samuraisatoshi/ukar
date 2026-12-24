import { toolPost, defaultWorkspaceId } from './client'

/**
 * Typed client for the "Gerar domain map" assisted guide
 * (CD-WEB-DOMAINMAP-WIZARD). Wraps the domainmap.suggest-roots backbone plus
 * the existing roots-add / analyze-all-async / rag-index tools the wizard
 * orchestrates. Every call carries workspace_id in the body — these handlers
 * read the body field, not only the X-Ukar-Workspace header.
 */

export interface SuggestRoot {
  path: string
  name: string
  language: string
  reason: string
  confidence: number
  registered: boolean
}
export interface AdvisoryItem {
  kind: 'exclude' | 'add' | 'note'
  path: string
  name?: string
  language?: string
  message: string
}
export interface Advisory {
  available: boolean
  reason?: string
  items?: AdvisoryItem[]
}
export interface RegisteredRoot {
  name: string
  path: string
  language?: string
}
export interface SuggestResp {
  workspace_id: string
  suggestions: SuggestRoot[]
  registered: RegisteredRoot[]
  advisory: Advisory
}

export interface AnalyzeTargetStatus {
  name: string
  path: string
  language?: string
  mode: string
  entity_count?: number
  relation_count?: number
  status: string
  error?: string
}
export interface AnalyzeAllStatusResp {
  job_id: string
  workspace_id: string
  status: string // "running" | "done"
  results: AnalyzeTargetStatus[]
}
export interface RagIndexStatusResp {
  job_id: string
  workspace_id: string
  status: string
  indexed_count: number
  total: number
  error?: string
}

function ws(): string {
  const w = defaultWorkspaceId()
  if (!w) throw new Error('no active workspace — select one in the sidebar')
  return w
}

export const suggestRoots = () => toolPost<SuggestResp>('domainmap.suggest-roots', { workspace_id: ws() })

export const addRoot = (name: string, path: string, language: string) =>
  toolPost<unknown>('domainmap.roots-add', { workspace_id: ws(), name, path, language })

export const removeRoot = (name: string) =>
  toolPost<unknown>('domainmap.roots-remove', { workspace_id: ws(), name })

export const startAnalyzeAll = () =>
  toolPost<{ job_id: string; status: string }>('domainmap.analyze-all-async', { workspace_id: ws() })

export const analyzeAllStatus = (jobId: string) =>
  toolPost<AnalyzeAllStatusResp>('domainmap.analyze-all-status', { job_id: jobId, workspace_id: ws() })

// force bypasses the 1-hour cooldown: the wizard has just registered roots and
// analyzed fresh entities, so re-embedding now is exactly the intent.
export const startRagIndex = () =>
  toolPost<{ job_id: string; status: string; total_entities: number }>('domainmap.rag-index', {
    workspace_id: ws(),
    force: true,
  })

export const ragIndexStatus = (jobId: string) =>
  toolPost<RagIndexStatusResp>('domainmap.rag-index-status', { job_id: jobId, workspace_id: ws() })
