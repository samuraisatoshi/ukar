/* Domain types matching ukar-core Go structs */

export type CardStatus = 'backlog' | 'grooming' | 'ready' | 'doing' | 'review' | 'tested' | 'done' | 'closed'
export type CardPriority = 'low' | 'medium' | 'high' | 'critical'
export type SprintStatus = 'planning' | 'active' | 'closed' | 'cancelled'
export type EpicStatus = 'draft' | 'active' | 'completed' | 'cancelled'

export interface Criterion {
  Description: string
  Met: boolean
}

export interface GitState {
  CommittedAt: string | null
  PushedAt: string | null
  MergedAt: string | null
}

export interface Card {
  ID: string
  Title: string
  Description: string
  Status: CardStatus
  Priority: CardPriority
  EpicID: string
  SprintID: string
  Agent: string
  ScopeDoc: string
  Branch: string
  Criteria: Criterion[]
  DependsOn: string[]
  Blocks: string[]
  CreatedAt: string
  StartedAt: string
  ActualTokens: number
  EstimatedTokens: number
  GitState: GitState
  Metadata: Record<string, unknown>
}

export interface Sprint {
  ID: string
  Name: string
  Goal: string
  Status: SprintStatus
  VelocityPlanned: number
  VelocityActual: number
  CreatedAt: string
  StartedAt: string
  ClosedAt: string
}

export interface Epic {
  ID: string
  Title: string
  Description: string
  Status: EpicStatus
  Cards: string[]
  CreatedAt: string
  StartedAt: string
}

export interface RoadmapRelease {
  ID: string
  Name: string
  Description: string
  TargetDate: string
  Status: string
  WorkspaceID: string
  CreatedAt: string
}

export interface RoadmapItem {
  ID: string
  ReleaseID: string
  Title: string
  Description: string
  /** A roadmap item may link more than one epic (wire field is epic_ids, plural). */
  EpicIDs: string[]
  Status: string
  Priority: number
  CompletedAt: string | null
}

export interface Workspace {
  id: string
  name: string
  directory: string
  status: string
  primaryLanguage: string
}

export interface BoardColumn {
  Status: string
  Cards: Card[]
}

export interface BoardView {
  Columns: BoardColumn[]
}

export interface SwarmEvent {
  id: string
  workerId: string
  at: number
  kind: 'worker-started' | 'worker-progressed' | 'worker-idled' | 'worker-blocked' | 'worker-completed' | 'worker-failed'
  cardRef?: string
  tail?: string
  tailAt?: number
  reason?: string
  err?: string
}
