import type { Card, Criterion } from '../api/types'
import type { CardTaskSummary, TaskContract, CardTaskStatus, UnitType } from '../api/cardtasks'

export type { Card, Criterion, CardTaskSummary, TaskContract, CardTaskStatus, UnitType }

/** Card meta gate row shown in kb-card-meta (phase/name/required/auto). */
export interface GateMeta {
  phase: string
  name: string
  required: boolean
  auto: boolean
}

/** Git progression for kb-card-meta (commit → push → merge). */
export interface GitStateView {
  committed?: string // commit hash (truncated) or '' when not committed
  pushed: boolean
  merged: boolean
}

/**
 * Real token usage for kb-card-meta, from token.card-report. There is no
 * "estimated tokens" or "review loops" source anywhere in the system (both
 * were speculative fields that never had real data behind them — removed
 * rather than fabricated; see CD-WEB-TOKENS-PER-ELEMENT).
 */
export interface TokenInfo {
  totalInput: number
  totalOutput: number
  recordCount: number
  costUsd: number
}

/** Rendered scope-doc for kb-scope-doc. */
export interface ScopeDoc {
  path?: string
  markdown?: string
  frontmatter?: Record<string, string>
}
