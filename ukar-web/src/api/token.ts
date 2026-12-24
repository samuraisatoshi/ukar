import { toolPost } from './client'

export interface CardTokenReport {
  cardId: string
  totalInput: number
  totalOutput: number
  recordCount: number
  costUsd: number
}

export interface SprintTokenReport {
  sprintId: string
  totalInput: number
  totalOutput: number
  agentCount: number
  cardCount: number
  recordCount: number
}

export interface EpicTokenReport {
  epicId: string
  totalInput: number
  totalOutput: number
  recordCount: number
  costUsd: number
  cardCount: number
  cards: CardTokenReport[]
}

/**
 * token.card-report/sprint-report return a bare `null` instead of `[]` when
 * nothing matches (confirmed against the real server) — coalesced here so
 * callers never special-case it.
 */
export const TokenAPI = {
  /** Omit cardId for every card that has any recorded usage (small result today — see CD-WEB-TOKENS-PER-ELEMENT). */
  getCardReport: async (cardId?: string): Promise<CardTokenReport[]> =>
    (await toolPost<CardTokenReport[] | null>('token.card-report', cardId ? { cardId } : {})) ?? [],

  getSprintReport: async (sprintId?: string): Promise<SprintTokenReport[]> =>
    (await toolPost<SprintTokenReport[] | null>('token.sprint-report', sprintId ? { sprintId } : {})) ?? [],

  getEpicReport: (epicId: string): Promise<EpicTokenReport> =>
    toolPost<EpicTokenReport>('token.epic-report', { epicId }),
}
