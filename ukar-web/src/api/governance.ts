import { toolPost } from './client'
import type {
  ApiKeyListResponse,
  ApiKeyRecord,
  AttemptRecordResult,
  CardClaimListResponse,
  CardClaimRecord,
  CompactResumePacket,
  CreateApiKeyRequest,
  DecisionTrailReport,
  IssuedApiKeyResponse,
  LandingRequestRecord,
  LandingStatusResponse,
  RecordFailedAttemptRequest,
  RevokeApiKeyResponse,
  StackEvaluation,
} from './governance-model'

export * from './governance-model'

export const GovernanceAPI = {
  async listApiKeys(): Promise<ApiKeyRecord[]> {
    const res = await toolPost<ApiKeyListResponse>('security.api-key-list', {})
    return res.items ?? []
  },

  createApiKey(req: CreateApiKeyRequest): Promise<IssuedApiKeyResponse> {
    return toolPost<IssuedApiKeyResponse>('security.api-key-create', {
      name: req.name,
      allowed_workspaces: req.allowed_workspaces ?? [],
      allowed_profiles: req.allowed_profiles ?? [],
      ttl_days: req.ttl_days ?? 90,
    })
  },

  revokeApiKey(id: string): Promise<RevokeApiKeyResponse> {
    return toolPost<RevokeApiKeyResponse>('security.api-key-revoke', { id })
  },

  verifyStack(params: { workspace_id: string; base: string; head?: string }): Promise<StackEvaluation> {
    return toolPost<StackEvaluation>('kanban.stack-verify', {
      workspace_id: params.workspace_id,
      base: params.base,
      head: params.head || 'HEAD',
    })
  },

  decisionTrailReport(params: { workspace_id: string; session_id?: string }): Promise<DecisionTrailReport> {
    const body: Record<string, unknown> = { workspace_id: params.workspace_id }
    if (params.session_id) body.session_id = params.session_id
    return toolPost<DecisionTrailReport>('context.decision-trail-report', body)
  },

  compactResume(params: {
    workspace_id: string
    session_id?: string
    card_id?: string
    task_id?: string
    max_tokens?: number
  }): Promise<CompactResumePacket> {
    const body: Record<string, unknown> = { workspace_id: params.workspace_id }
    if (params.session_id) body.session_id = params.session_id
    if (params.card_id) body.card_id = params.card_id
    if (params.task_id) body.task_id = params.task_id
    if (params.max_tokens) body.max_tokens = params.max_tokens
    return toolPost<CompactResumePacket>('context.compact-resume', body)
  },

  recordFailedAttempt(req: RecordFailedAttemptRequest): Promise<AttemptRecordResult> {
    const body: Record<string, unknown> = {
      workspace_id: req.workspace_id,
      approach: req.approach,
      error_summary: req.error_summary,
    }
    if (req.session_id) body.session_id = req.session_id
    if (req.card_id) body.card_id = req.card_id
    if (req.task_id) body.task_id = req.task_id
    if (req.premise_id) body.premise_id = req.premise_id
    return toolPost<AttemptRecordResult>('context.failed-attempt-record', body)
  },

  async listCardClaims(workspaceId: string): Promise<CardClaimRecord[]> {
    const res = await toolPost<CardClaimListResponse>('swarm.claims-list', { workspace_id: workspaceId })
    return res.items ?? []
  },

  async listLandings(workspaceId: string, targetBranch?: string): Promise<LandingRequestRecord[]> {
    const body: Record<string, unknown> = { workspace_id: workspaceId }
    if (targetBranch) body.target_branch = targetBranch
    const res = await toolPost<LandingStatusResponse>('swarm.land-status', body)
    return res.items ?? []
  },
}

/** Triggers a browser download for a TSV payload and releases the temporary object URL. */
export function downloadTsvFile(tsv: string, filename: string): void {
  const blob = new Blob([tsv], { type: 'text/tab-separated-values;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  try {
    link.click()
  } finally {
    link.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 0)
  }
}
