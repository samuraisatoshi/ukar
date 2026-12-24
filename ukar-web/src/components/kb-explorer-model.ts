import type { RoadmapRelease, RoadmapItem, Epic, Card, Sprint } from '../api/index'
import type { SearchNote } from '../api/index'

/**
 * Pure data model + graph-building logic for kb-explorer, split out to keep
 * the component under the 550-LOC limit. No Lit/DOM dependency — safe to
 * unit test in isolation.
 */

export type RootMode = 'roadmap' | 'sprints' | 'kb' | 'tips' | 'sessions'
export type NodeKind = 'release' | 'epic' | 'card' | 'cardtask' | 'sprint' | 'bucket' | 'kb' | 'tip' | 'session' | 'checkpoint' | 'todo'

/** Kinds that show the full tab set (Docs/Deps/Agent); the rest only show Detalhes. */
export const CORE_KINDS: ReadonlySet<NodeKind> = new Set(['release', 'epic', 'card', 'cardtask', 'sprint', 'bucket'])

export interface NodeData {
  kind: NodeKind
  title: string
  status: string
  priority: string
  assignee: string
  dependsOn: string[]
  blocks: string[]
  isUnlinked: boolean
  /** Only set on synthetic buckets, whose children aren't inferable from `kind` alone. */
  childLabelOverride?: string
  /** Rich text for non-core kinds (kb/tip/session/checkpoint/todo), shown in Detalhes. */
  richProblem?: string
  richBody?: string
  /** kb entries need a lazy fetch (workspace.kb-get) for the full problem/solution text. */
  richLoaded?: boolean
  /** Agent Context (epic only) — context.search results mentioning the epic's title, lazy-loaded. */
  agentNotes?: SearchNote[]
  agentNotesLoaded?: boolean
}

export interface ColumnItem {
  id: string
  title: string
  status: string
  statusColor: string
  hasChildren: boolean
  isSelected: boolean
  isUnlinked: boolean
}

export interface Column {
  label: string
  width: string
  items: ColumnItem[]
}

export const BUCKET_NO_RELEASE = '\u0000bucket:no-release'
export const BUCKET_NO_EPIC = '\u0000bucket:no-epic'
export const BUCKET_NO_SPRINT = '\u0000bucket:no-sprint'

export const CHILD_KIND_LABEL: Record<NodeKind, string> = {
  release: 'Epics',
  epic: 'Cards',
  card: 'Card-Tasks',
  cardtask: '',
  sprint: 'Cards',
  bucket: '',
  kb: '',
  tip: '',
  session: 'Objetos',
  checkpoint: '',
  todo: '',
}

export function statusColor(status: string): string {
  const s = status.toLowerCase()
  if (['done', 'validated', 'integrated', 'completed'].includes(s)) return 'var(--good)'
  if (['doing', 'active', 'in-progress', 'in_progress'].includes(s)) return 'var(--accent)'
  if (['review', 'tested', 'pending'].includes(s)) return 'var(--warn)'
  if (['blocked', 'critical', 'cancelled'].includes(s)) return 'var(--crit)'
  return 'var(--text-muted)'
}

export function priorityColor(p: string): string {
  if (p === 'high' || p === 'critical') return 'var(--high)'
  if (p === 'medium') return 'var(--medium)'
  if (p === 'low') return 'var(--low)'
  return 'var(--text-muted)'
}

export interface ExplorerGraph {
  nodes: Map<string, NodeData>
  children: Map<string, string[]>
  rootsByMode: Record<RootMode, string[]>
}

/** Builds the roadmap/sprints node graph from the four top-level API responses. */
export function buildExplorerGraph(
  releases: RoadmapRelease[],
  itemsByRelease: Map<string, RoadmapItem[]>,
  epics: Epic[],
  cards: Card[],
  sprints: Sprint[],
): ExplorerGraph {
  const nodes = new Map<string, NodeData>()
  const children = new Map<string, string[]>()
  const rootsByMode: Record<RootMode, string[]> = { roadmap: [], sprints: [], kb: [], tips: [], sessions: [] }

  const linkedEpicIds = new Set<string>()

  for (const r of releases) {
    nodes.set(r.ID, {
      kind: 'release', title: r.Name, status: r.Status, priority: '', assignee: '',
      dependsOn: [], blocks: [], isUnlinked: false,
    })
    const items = itemsByRelease.get(r.ID) ?? []
    const epicIds = [...new Set(items.flatMap(i => i.EpicIDs).filter(Boolean))]
    epicIds.forEach(id => linkedEpicIds.add(id))
    children.set(r.ID, epicIds)
  }

  const orphanEpicIds: string[] = []
  for (const e of epics) {
    const isUnlinked = !linkedEpicIds.has(e.ID)
    nodes.set(e.ID, {
      kind: 'epic', title: e.Title, status: e.Status, priority: '', assignee: '',
      dependsOn: [], blocks: [], isUnlinked,
    })
    const cardIds = cards.filter(c => c.EpicID === e.ID).map(c => c.ID)
    children.set(e.ID, cardIds)
    if (isUnlinked) orphanEpicIds.push(e.ID)
  }

  for (const c of cards) {
    nodes.set(c.ID, {
      kind: 'card', title: c.Title, status: c.Status, priority: c.Priority, assignee: c.Agent,
      dependsOn: c.DependsOn ?? [], blocks: c.Blocks ?? [], isUnlinked: false,
    })
  }
  const orphanCardIdsByEpic = cards.filter(c => !c.EpicID).map(c => c.ID)
  const orphanCardIdsBySprint = cards.filter(c => !c.SprintID).map(c => c.ID)

  for (const s of sprints) {
    nodes.set(s.ID, {
      kind: 'sprint', title: s.Name, status: s.Status, priority: '', assignee: '',
      dependsOn: [], blocks: [], isUnlinked: false,
    })
    children.set(s.ID, cards.filter(c => c.SprintID === s.ID).map(c => c.ID))
  }

  rootsByMode.roadmap = releases.map(r => r.ID)
  if (orphanEpicIds.length || orphanCardIdsByEpic.length) {
    nodes.set(BUCKET_NO_RELEASE, {
      kind: 'bucket', title: '(No release)', status: 'n/a', priority: '', assignee: '',
      dependsOn: [], blocks: [], isUnlinked: true, childLabelOverride: 'Epics',
    })
    const releaseBucketChildren = [...orphanEpicIds]
    if (orphanCardIdsByEpic.length) {
      nodes.set(BUCKET_NO_EPIC, {
        kind: 'bucket', title: '(No epic)', status: 'n/a', priority: '', assignee: '',
        dependsOn: [], blocks: [], isUnlinked: true, childLabelOverride: 'Cards',
      })
      children.set(BUCKET_NO_EPIC, orphanCardIdsByEpic)
      releaseBucketChildren.push(BUCKET_NO_EPIC)
    }
    children.set(BUCKET_NO_RELEASE, releaseBucketChildren)
    rootsByMode.roadmap.push(BUCKET_NO_RELEASE)
  }

  rootsByMode.sprints = sprints.map(s => s.ID)
  if (orphanCardIdsBySprint.length) {
    nodes.set(BUCKET_NO_SPRINT, {
      kind: 'bucket', title: '(No sprint)', status: 'n/a', priority: '', assignee: '',
      dependsOn: [], blocks: [], isUnlinked: true, childLabelOverride: 'Cards',
    })
    children.set(BUCKET_NO_SPRINT, orphanCardIdsBySprint)
    rootsByMode.sprints.push(BUCKET_NO_SPRINT)
  }

  return { nodes, children, rootsByMode }
}

export interface BuildColumnsParams {
  rootMode: RootMode
  rootsByMode: Record<RootMode, string[]>
  path: string[]
  nodes: Map<string, NodeData>
  getChildIds: (id: string) => string[] | undefined
  rootLabel: string
}

/** Builds the Miller-columns view from the current path + node graph. */
export function buildExplorerColumns(params: BuildColumnsParams): Column[] {
  const { rootsByMode, rootMode, path, nodes, getChildIds, rootLabel } = params
  const columns: Column[] = []
  let currentIds = rootsByMode[rootMode]
  let colIdx = 0
  while (colIdx < 6) {
    const selId = path[colIdx] ?? null
    const prevNode = colIdx > 0 ? nodes.get(path[colIdx - 1]) : undefined
    const label = colIdx === 0 ? rootLabel : (prevNode ? (prevNode.childLabelOverride ?? CHILD_KIND_LABEL[prevNode.kind]) : '')
    const items: ColumnItem[] = currentIds.map(id => {
      const node = nodes.get(id)
      const kids = getChildIds(id)
      const lazyKind = node?.kind === 'card' || node?.kind === 'session'
      return {
        id,
        title: node?.title ?? id,
        status: node?.status ?? '',
        statusColor: statusColor(node?.status ?? ''),
        hasChildren: lazyKind ? true : !!(kids && kids.length),
        isSelected: id === selId,
        isUnlinked: !!node?.isUnlinked,
      }
    })
    columns.push({ label, width: '258px', items })
    if (!selId) break
    const kids = getChildIds(selId)
    if (kids === undefined || !kids.length) break
    currentIds = kids
    colIdx++
  }
  const width = columns.length <= 1 ? '680px' : columns.length === 2 ? '340px' : '258px'
  columns.forEach(c => { c.width = width })
  return columns
}

export interface Crumb {
  label: string
  onClick: () => void
  isLast: boolean
}

export const ROOT_LABELS: Record<RootMode, string> = {
  roadmap: 'Releases', sprints: 'Sprints', kb: 'Workspace KB', tips: 'Workspace Tips', sessions: 'Sessions',
}

export const ROOT_CRUMB_LABELS: Record<RootMode, string> = {
  roadmap: 'Roadmap', sprints: 'Sprints', kb: 'Workspace KB', tips: 'Workspace Tips', sessions: 'Context Sessions',
}

export const ROOT_HINTS: Record<RootMode, string> = {
  roadmap: 'Release → Epic → Card → Card-Task.',
  sprints: 'Sprint → Card → Card-Task.',
  kb: 'Published entries from workspace_kb-add/-publish.',
  tips: 'Conventions recorded via workspace_tip-add.',
  sessions: 'Session → Checkpoints + Todos (notes have no list endpoint — text search only).',
}

export function buildExplorerCrumbs(
  rootMode: RootMode,
  path: string[],
  nodes: Map<string, NodeData>,
  goToCrumb: (idx: number) => void,
): Crumb[] {
  const rootLabel = ROOT_CRUMB_LABELS[rootMode]
  const crumbs: Crumb[] = [{ label: rootLabel, onClick: () => goToCrumb(-1), isLast: path.length === 0 }]
  path.forEach((id, idx) => {
    const node = nodes.get(id)
    crumbs.push({ label: node?.title ?? id, onClick: () => goToCrumb(idx), isLast: idx === path.length - 1 })
  })
  return crumbs
}
