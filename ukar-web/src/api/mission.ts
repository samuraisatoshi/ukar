import { toolPost, toolGet, defaultWorkspaceId } from './client'

/** Wire shape of kanban.board-stats. */
export interface BoardStats {
  ByStatus: Record<string, number>
  Total: number
  Done: number
}

/** Wire shape of a single agent.roster session entry (subset used here). */
export interface RosterSession {
  session_id: string
  workspace_id: string
  kind: string
  client: string
  alias: string
  online: boolean
  last_seen: string
}

/** Wire shape of token.summary. */
export interface TokenSummary {
  totalInput: number
  totalOutput: number
  recordCount: number
  agentCount: number
  cardCount: number
  sprintCount: number
  costUsd: number
}

/** Wire shape of a deploy.manifest-list entry (subset used here). */
interface ManifestEntry {
  service: string
  env: string
}

export interface MissionVitals {
  boardStats: BoardStats
  agentsOnline: number
  agentsTotal: number
  tokenSummary: TokenSummary
  manifestCount: number
}

export const MissionAPI = {
  getBoardStats: (): Promise<BoardStats> => toolPost<BoardStats>('kanban.board-stats', {}),

  /** Roster sessions for the current workspace — agent.roster is A2A-global, filtered client-side. */
  getWorkspaceAgentSessions: async (): Promise<RosterSession[]> => {
    const wsId = defaultWorkspaceId()
    const res = await toolGet<{ count: number; sessions: RosterSession[] }>('/tools/agent.roster')
    return res.sessions.filter(s => s.workspace_id === wsId)
  },

  /** Agents online/total for the current workspace (count-only convenience over getWorkspaceAgentSessions). */
  getWorkspaceAgents: async (): Promise<{ online: number; total: number }> => {
    const sessions = await MissionAPI.getWorkspaceAgentSessions()
    return { online: sessions.filter(s => s.online).length, total: sessions.length }
  },

  getTokenSummary: (): Promise<TokenSummary> => toolPost<TokenSummary>('token.summary', {}),

  /** Deploy manifests configured for this service — no per-workspace pipeline-run data exists yet (local-dev tool). */
  getManifestCount: async (): Promise<number> => {
    const res = await toolPost<{ count: number; items: ManifestEntry[] }>('deploy.manifest-list', {})
    return res.count
  },
}
