export interface ApiKeyRecord {
  id: string
  name: string
  key_prefix: string
  allowed_workspaces: string[]
  allowed_profiles: string[]
  created_at: string
  expires_at?: string
  revoked_at?: string
  last_used_at?: string
}

export interface ApiKeyListResponse {
  count: number
  items: ApiKeyRecord[] | null
}

export interface CreateApiKeyRequest {
  name: string
  allowed_workspaces?: string[]
  allowed_profiles?: string[]
  ttl_days?: number
}

export interface IssuedApiKeyResponse {
  id: string
  name: string
  key_prefix: string
  key: string
  allowed_workspaces: string[]
  allowed_profiles: string[]
  created_at: string
  expires_at?: string
}

export interface RevokeApiKeyResponse {
  ack: boolean
  id: string
}

export interface CommitVerdictResult {
  sha: string
  patch_id: string
  subject: string
  verified: boolean
  verdict?: string
  judge_id?: string
  reason?: string
}

export interface StackEvaluation {
  base: string
  head: string
  total_commits: number
  verified_contiguous: number
  ceiling_sha?: string
  ready_to_land: boolean
  first_blocker_sha?: string
  first_blocker_reason?: string
  commits: CommitVerdictResult[]
}

export interface DecisionTrailReport {
  session_id: string
  workspace_id: string
  row_count: number
  tsv: string
}

export interface DeadEndEntry {
  fingerprint: string
  approach: string
  error_summary: string
  count: number
}

export interface CompactResumePacket {
  workspace_id: string
  session_id?: string
  card_id?: string
  task_id?: string
  purpose?: string
  last_action?: string
  plan_state?: string
  decisions?: string[]
  dead_ends?: DeadEndEntry[]
  token_estimate: number
  max_tokens: number
  truncated: boolean
  summary: string
}

export interface RecordFailedAttemptRequest {
  workspace_id: string
  session_id?: string
  card_id?: string
  task_id?: string
  approach: string
  error_summary: string
  premise_id?: string
}

export interface AttemptRecordResult {
  attempt: {
    id: string
    workspace_id: string
    card_id?: string
    task_id?: string
    session_id?: string
    approach: string
    error_summary: string
    error_fingerprint: string
    premise_id?: string
    created_at: string
  }
  repeat_count: number
  loop_detected: boolean
  warning?: string
}

/** Splits a comma- or whitespace-delimited scope list, dropping empties and duplicates. */
export function parseScopeCsv(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,\s]+/)) {
    const trimmed = part.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

/** Parses a workspace scope list, failing closed to [fallbackWorkspace] when blank or delimiters-only. */
export function resolveScopedWorkspaces(raw: string, fallbackWorkspace: string): string[] {
  const parsed = parseScopeCsv(raw)
  if (parsed.length > 0) return parsed
  const fallback = fallbackWorkspace.trim()
  return fallback ? [fallback] : []
}

/** Returns the effective lifecycle status of an API key record. */
export function apiKeyStatus(k: ApiKeyRecord, nowMs = Date.now()): 'active' | 'revoked' | 'expired' {
  if (k.revoked_at) return 'revoked'
  if (k.expires_at) {
    const expMs = Date.parse(k.expires_at)
    if (!Number.isNaN(expMs) && expMs <= nowMs) return 'expired'
  }
  return 'active'
}

/** Returns a short prefix of a commit SHA or patch ID. */
export function shortSha(sha?: string, n = 7): string {
  const trimmed = (sha ?? '').trim()
  if (!trimmed) return '—'
  return trimmed.slice(0, Math.max(1, n))
}

/** Builds a safe TSV download filename for a workspace decision trail. */
export function buildDecisionTrailFilename(workspaceId: string, sessionId?: string): string {
  const safe = (v: string) => v.trim().replace(/[^a-zA-Z0-9._-]+/g, '-').replace(/^-+|-+$/g, '')
  const ws = safe(workspaceId) || 'workspace'
  const sid = safe(sessionId ?? '') || 'latest'
  return `decision-trail-${ws}-${sid}.tsv`
}

/** Returns up to maxLines non-empty lines from a TSV string plus whether it was truncated. */
export function previewTsvLines(tsv: string, maxLines = 15): { lines: string[]; truncated: boolean } {
  const all = tsv.split(/\r?\n/).filter(line => line.length > 0)
  const cap = Math.max(1, maxLines)
  return {
    lines: all.slice(0, cap),
    truncated: all.length > cap,
  }
}

export interface CardClaimRecord {
  workspace_id: string
  card_id: string
  claimed_by: string
  org_role: string
  claimed_at: string
  expires_at: string
}

export interface CardClaimListResponse {
  count: number
  items: CardClaimRecord[] | null
}

export interface LandingGateSummary {
  integrated: boolean
  review_pass: boolean
  edges_clean: boolean
  formal_clean: boolean
  measured_benchmark?: boolean
  evidence_ref?: string
}

export interface LandingRequestRecord {
  workspace_id: string
  id: string
  card_id: string
  source_branch: string
  target_branch: string
  requested_by: string
  claimed_role: string
  lander_id?: string
  status: 'queued' | 'verifying' | 'landed' | 'rejected'
  gate_summary: LandingGateSummary
  error_reason?: string
  created_at: string
  started_at?: string
  finished_at?: string
}

export interface LandingStatusResponse {
  count: number
  items: LandingRequestRecord[] | null
}

/** Summarizes passing gate flags for a landing request as a compact label list. */
export function summarizeLandingGates(g: LandingGateSummary): string {
  const parts: string[] = []
  if (g.integrated) parts.push('integrated')
  if (g.review_pass) parts.push('review')
  if (g.edges_clean) parts.push('edges')
  if (g.formal_clean) parts.push('formal')
  if (g.measured_benchmark) parts.push('bench')
  return parts.length > 0 ? parts.join(' · ') : 'pending'
}
