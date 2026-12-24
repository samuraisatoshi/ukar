import { toolGet, toolPost, defaultWorkspaceId } from './client'

export interface Session {
  id: string
  purpose: string
  state: string
  sessionType: string
  startedAt: string
  finishedAt?: string
  summary?: string
}

export interface Checkpoint {
  id: string
  sessionId: string
  sequence: number
  content: string
  currentAction?: string
  createdAt: string
}

export interface Todo {
  id: string
  sessionId: string
  content: string
  status: string
  priority: number
}

export interface SearchNote {
  id: string
  content: string
  noteType: string
  tags: string[]
  createdAt: string
}

/** Wire shape of context.session-list — note this one is GET with a query string, not POST. */
interface SessionDTO {
  id: string
  purpose: string
  state: string
  session_type: string
  started_at: string
  finished_at?: string
  summary?: string
}

interface CheckpointDTO {
  id: string
  session_id: string
  sequence: number
  content: string
  current_action?: string
  created_at: string
}

/** context.todo-list is the one endpoint in this file that wires PascalCase fields. */
interface TodoDTO {
  ID: string
  SessionID: string
  Content: string
  Status: string
  Priority: number
}

interface SearchNoteDTO {
  id: string
  content: string
  type: string
  tags?: string[]
  created_at: string
}

export const ContextAPI = {
  listSessions: async (workspaceId?: string): Promise<Session[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolGet<SessionDTO[]>('/tools/context.session-list', wid ? { workspaceId: wid } : {})
    return (res ?? []).map(d => ({
      id: d.id, purpose: d.purpose, state: d.state, sessionType: d.session_type,
      startedAt: d.started_at, finishedAt: d.finished_at, summary: d.summary,
    }))
  },

  /** Notes have no listing endpoint — only context.search, which requires a query. Omitted here. */
  listCheckpoints: async (sessionId: string): Promise<Checkpoint[]> => {
    const res = await toolPost<{ checkpoints?: CheckpointDTO[] }>('context.checkpoint-list', { session_id: sessionId })
    return (res.checkpoints ?? []).map(d => ({
      id: d.id, sessionId: d.session_id, sequence: d.sequence, content: d.content,
      currentAction: d.current_action, createdAt: d.created_at,
    }))
  },

  /** Todos are listed per workspace, not per session — filter by SessionID client-side. */
  listTodos: async (workspaceId?: string): Promise<Todo[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolPost<{ todos?: TodoDTO[] }>('context.todo-list', wid ? { workspace_id: wid } : {})
    return (res.todos ?? []).map(d => ({
      id: d.ID, sessionId: d.SessionID, content: d.Content, status: d.Status, priority: d.Priority,
    }))
  },

  /** context.search requires a query — used as the textual correlation for Agent Context per epic. */
  search: async (query: string, workspaceId?: string): Promise<SearchNote[]> => {
    const wid = workspaceId ?? defaultWorkspaceId()
    const res = await toolGet<SearchNoteDTO[] | null>('/tools/context.search', { workspaceId: wid ?? '', q: query })
    return (res ?? []).map(d => ({ id: d.id, content: d.content, noteType: d.type, tags: d.tags ?? [], createdAt: d.created_at }))
  },
}
