import { toolPost } from './client'
import type { Card, BoardView, CardStatus, CardPriority, Criterion } from './types'

export interface CardFilter extends Record<string, unknown> {
  status?: CardStatus
  priority?: CardPriority
  sprintId?: string
  epicId?: string
  agent?: string
  includeDone?: boolean
  workspaceId?: string
  limit?: number
}

/**
 * kanban.card-list's real schema is snake_case (epic_id/sprint_id/
 * include_done/workspace_id — confirmed against the Go handler and the MCP
 * tool schema), but CardFilter is camelCase for TS ergonomics. Sending the
 * filter object as-is silently no-ops sprintId/epicId: the backend never
 * sees them under any key it recognizes, so it falls through to its
 * unfiltered default — a real, confirmed bug (found while per-sprint card
 * loading on the Sprints page returned unrelated cards for every sprint).
 * `priority`/`agent` aren't in the real schema at all; they're left as
 * harmless no-ops here rather than silently dropped, to avoid widening this
 * fix beyond the two filters actually broken.
 */
function toCardListWire(f: CardFilter): Record<string, unknown> {
  return {
    status: f.status,
    sprint_id: f.sprintId,
    epic_id: f.epicId,
    include_done: f.includeDone,
    workspace_id: f.workspaceId,
    limit: f.limit,
  }
}

/**
 * Wire shape of kanban.card-list (slim) / card-get (full) — lowercase
 * snake_case top-level. card-list omits most fields; card-get includes them.
 */
interface CardDTO {
  id: string
  title: string
  status: CardStatus
  priority: CardPriority
  sprint_id?: string
  epic_id?: string
  agent?: string
  description?: string
  scope_doc?: string
  branch?: string
  criteria?: Criterion[]
  depends_on?: string[]
  blocks?: string[]
  created_at?: string
  started_at?: string
  actual_tokens?: number
  estimated_tokens?: number
  git_state?: { committed_at?: string | null; pushed_at?: string | null; merged_at?: string | null }
  metadata?: Record<string, unknown>
}

/** Anti-corruption map: lowercase API DTO → uppercase domain Card (slim fields default). */
function toCard(d: CardDTO): Card {
  return {
    ID: d.id,
    Title: d.title,
    Description: d.description ?? '',
    Status: d.status,
    Priority: d.priority,
    EpicID: d.epic_id ?? '',
    SprintID: d.sprint_id ?? '',
    Agent: d.agent ?? '',
    ScopeDoc: d.scope_doc ?? '',
    Branch: d.branch ?? '',
    Criteria: d.criteria ?? [],
    DependsOn: d.depends_on ?? [],
    Blocks: d.blocks ?? [],
    CreatedAt: d.created_at ?? '',
    StartedAt: d.started_at ?? '',
    ActualTokens: d.actual_tokens ?? 0,
    EstimatedTokens: d.estimated_tokens ?? 0,
    GitState: {
      CommittedAt: d.git_state?.committed_at ?? null,
      PushedAt: d.git_state?.pushed_at ?? null,
      MergedAt: d.git_state?.merged_at ?? null,
    },
    Metadata: d.metadata ?? {},
  }
}

export const KanbanAPI = {
  listCards: async (filter: CardFilter = {}): Promise<Card[]> => {
    // card-list wraps the slice as { cards, total }; tolerate a bare array too.
    const res = await toolPost<{ cards?: CardDTO[] } | CardDTO[]>('kanban.card-list', toCardListWire(filter))
    const list = Array.isArray(res) ? res : (res.cards ?? [])
    return list.map(toCard)
  },

  // `full: true` is required — without it kanban.card-get returns the same
  // slim projection as card-list (toSlimCard, internal/infra/httpapi/kanban/
  // board.go), silently omitting ScopeDoc/GitState/Branch/DependsOn/Blocks/
  // GateTasks/tokens/Metadata. Confirmed missing (CD-WEB-023/024): the detail
  // panel's DependsOn/GitState/ScopeDoc had been rendering empty-state for
  // every card, not because those fields were actually empty in the domain.
  getCard: async (id: string): Promise<Card> =>
    toCard(await toolPost<CardDTO>('kanban.card-get', { id, full: true })),

  listColumns: (): Promise<BoardView> =>
    toolPost<BoardView>('kanban.board-view', {}),

  /** Moves a card through the FSM. Throws ApiError on an invalid transition — caller surfaces it. */
  moveCard: async (id: string, to: CardStatus): Promise<void> => {
    await toolPost('kanban.card-move', { id, to })
  },

  /** Creates a card in backlog (CardService.Create always starts there; status is not settable here). */
  createCard: async (title: string): Promise<Card> =>
    toCard(await toolPost<CardDTO>('kanban.card-create', { title, priority: 'medium' })),
}
