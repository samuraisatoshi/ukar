import { toolGet, toolPost, defaultWorkspaceId } from './client'

export type FactoryProbeState =
  | 'ready_local_auth'
  | 'ready_api_key'
  | 'login_required'
  | 'cli_not_found'
  | 'native'

export interface FactoryStatus {
  id: string
  display_name: string
  state: FactoryProbeState
  has_local_cli: boolean
  cli_path?: string
  local_auth_ready: boolean
  supports_acp: boolean
  supports_sdk: boolean
  api_key_configured: boolean
  key_fingerprint?: string
  key_masked?: string
  default_model?: string
  detail?: string
}

export interface FactoryRoutingConfig {
  workspace_id: string
  default_factory: string
  reviewer_factory?: string
  preferred_auth?: string
  role_bindings?: Record<string, string>
}

export interface ProviderListResponse {
  providers: FactoryStatus[]
  routing: FactoryRoutingConfig
}

export interface ProviderConfigureRequest {
  workspace_id?: string
  factory?: string
  api_key?: string
  default_factory?: string
  reviewer_factory?: string
  preferred_auth?: string
}

export interface ProviderTestResponse {
  ok: boolean
  provider: FactoryStatus
}

export const ProvidersAPI = {
  list: (workspaceId = defaultWorkspaceId()): Promise<ProviderListResponse> =>
    toolGet<ProviderListResponse>(
      `/tools/provider.list${workspaceId ? `?workspace_id=${encodeURIComponent(workspaceId)}` : ''}`,
    ),
  configure: (req: ProviderConfigureRequest): Promise<Record<string, unknown>> =>
    toolPost('/tools/provider.configure', req as unknown as Record<string, unknown>),
  test: (factory: string): Promise<ProviderTestResponse> =>
    toolPost<ProviderTestResponse>('/tools/provider.test', { factory }),
  revoke: (factory: string): Promise<{ ok: boolean; factory: string; revoked: boolean }> =>
    toolPost('/tools/provider.revoke', { factory }),
}
