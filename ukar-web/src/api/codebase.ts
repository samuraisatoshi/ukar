import { authHeader, getActiveWorkspaceOverride, notifyUnauthorized } from './client'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''

export interface GraphDoc { id: string; type: string; title: string; html: string }
export interface GraphCommit { hash: string; author: string; date: string; message: string }
export interface GraphNode {
  id: string
  pkg: string
  label: string
  count: number
  group: string
  docs?: GraphDoc[]
  docs_omitted?: number
  git?: { commits: GraphCommit[]; omitted?: number }
}
export interface GraphEdge { source: string; target: string; weight: number; kind: string }
export interface GraphData { nodes: GraphNode[]; edges: GraphEdge[] }

/**
 * Package-level domain-map graph for the active workspace. Consumes the webui
 * JSON variant (CD-WEB-CODEBASE-EXPLORER-W1) — same GraphData the HTML export
 * builds, served as JSON so the console draws its own graph + sidebar.
 */
export async function fetchCodebaseGraph(): Promise<GraphData> {
  const ws = getActiveWorkspaceOverride() ?? import.meta.env.VITE_UKAR_WORKSPACE_ID
  if (!ws) throw new Error('no active workspace — select one in the sidebar')
  const res = await fetch(`${BASE_URL}/ui/domainmap-graph?format=json&workspace_id=${encodeURIComponent(ws)}`, {
    headers: authHeader(),
  })
  if (!res.ok) {
    notifyUnauthorized(res.status)
    throw new Error(`domainmap-graph HTTP ${res.status}`)
  }
  const data = (await res.json()) as GraphData
  return { nodes: data.nodes ?? [], edges: data.edges ?? [] }
}
