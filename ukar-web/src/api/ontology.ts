import { authHeader, getActiveWorkspaceOverride, notifyUnauthorized } from './client'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''

export interface OntologyNode {
  id: string
  workspace_id: string
  kind: string
  title: string
  description?: string
  status: string
  criticality?: string
  metadata?: Record<string, string>
}

export interface OntologyEdge {
  id: string
  workspace_id: string
  from_kind: string
  from_id: string
  to_kind: string
  to_id: string
  kind: string
  status: string
  provenance?: string
  target_hash?: string
}

export interface OntologySummary {
  workspace_id: string
  total_nodes: number
  total_edges: number
  nodes_by_kind?: Record<string, number>
  edges_by_kind?: Record<string, number>
}

export interface OntologyGraphExport {
  workspace_id: string
  nodes: OntologyNode[]
  edges: OntologyEdge[]
  drifted: OntologyEdge[]
  summary: OntologySummary
}

function activeWorkspace(): string {
  const ws = getActiveWorkspaceOverride() ?? import.meta.env.VITE_UKAR_WORKSPACE_ID
  if (!ws) throw new Error('no active workspace — select one in the sidebar')
  return ws
}

export async function fetchOntologyGraph(): Promise<OntologyGraphExport> {
  const ws = activeWorkspace()
  const res = await fetch(`${BASE_URL}/tools/ontology.graph-export`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Ukar-Workspace': ws,
      ...authHeader(),
    },
    body: JSON.stringify({ workspace_id: ws }),
  })
  if (!res.ok) {
    notifyUnauthorized(res.status)
    throw new Error(`ontology.graph-export HTTP ${res.status}`)
  }
  const data = (await res.json()) as Partial<OntologyGraphExport>
  return {
    workspace_id: data.workspace_id ?? ws,
    nodes: data.nodes ?? [],
    edges: data.edges ?? [],
    drifted: data.drifted ?? [],
    summary: data.summary ?? { workspace_id: ws, total_nodes: 0, total_edges: 0 },
  }
}

export async function fetchOntologyDrifted(): Promise<OntologyEdge[]> {
  const ws = activeWorkspace()
  const res = await fetch(`${BASE_URL}/tools/ontology.drift-list`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'X-Ukar-Workspace': ws,
      ...authHeader(),
    },
    body: JSON.stringify({ workspace_id: ws }),
  })
  if (!res.ok) {
    notifyUnauthorized(res.status)
    throw new Error(`ontology.drift-list HTTP ${res.status}`)
  }
  const data = (await res.json()) as { drifted?: OntologyEdge[] }
  return data.drifted ?? []
}
