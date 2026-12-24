import type { SwarmEvent } from './types'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''

/** Live connection state of an event stream. */
export type StreamState = 'connecting' | 'open' | 'reconnecting' | 'closed'

export interface EventStreamOptions<T> {
  /** Handler for default (unnamed) `data:` frames. */
  onMessage?: (data: T) => void
  /** Named SSE events → typed handler (server `event: <name>` frames). */
  events?: Record<string, (data: T) => void>
  /** Connection state transitions. */
  onState?: (state: StreamState) => void
  /** Max reconnect attempts before giving up (default 10). */
  maxRetries?: number
  /** Base backoff in ms (default 1000). */
  baseMs?: number
  /** Backoff ceiling in ms (default 30000). */
  capMs?: number
}

export interface EventStreamHandle {
  /** Current connection state. */
  readonly state: StreamState
  /** Stop the stream and cancel any pending reconnect (idempotent). */
  close: () => void
}

/**
 * Robust EventSource wrapper: exponential backoff with jitter, retry counter
 * reset on open, routing of default and named frames, typed JSON payloads, and
 * connection-state callbacks. EventSource cannot set an Authorization header, so
 * the bearer token is appended as `?token=` (server RequireToken accepts it).
 */
export function createEventStream<T = unknown>(
  path: string,
  opts: EventStreamOptions<T> = {},
): EventStreamHandle {
  const { onMessage, events = {}, onState, maxRetries = 10, baseMs = 1000, capMs = 30_000 } = opts

  let es: EventSource | null = null
  let retries = 0
  let closed = false
  let timer: ReturnType<typeof setTimeout> | null = null
  let state: StreamState = 'connecting'

  const setState = (s: StreamState): void => {
    state = s
    onState?.(s)
  }

  const route = (raw: string, cb?: (d: T) => void): void => {
    if (!cb) return
    try {
      cb(JSON.parse(raw) as T)
    } catch {
      /* malformed frame — skip, never throw */
    }
  }

  const connect = (): void => {
    es = new EventSource(withToken(`${BASE_URL}${path}`))
    es.onopen = () => {
      retries = 0
      setState('open')
    }
    if (onMessage) {
      es.onmessage = (e: MessageEvent) => route(e.data as string, onMessage)
    }
    for (const [name, cb] of Object.entries(events)) {
      es.addEventListener(name, (e: Event) => route((e as MessageEvent).data as string, cb))
    }
    es.onerror = () => {
      es?.close()
      es = null
      if (closed) return
      if (retries >= maxRetries) {
        setState('closed')
        return
      }
      const backoff = Math.min(baseMs * 2 ** retries, capMs)
      const jitter = Math.random() * 0.3 * backoff
      retries++
      setState('reconnecting')
      timer = setTimeout(connect, backoff + jitter)
    }
  }

  connect()

  return {
    get state(): StreamState {
      return state
    },
    close(): void {
      closed = true
      if (timer) clearTimeout(timer)
      es?.close()
      es = null
      setState('closed')
    },
  }
}

/** Append the bearer token as a query param (EventSource can't set headers). */
function withToken(rawUrl: string): string {
  const token =
    import.meta.env.VITE_UKAR_API_TOKEN ??
    (typeof window !== 'undefined' ? (window as unknown as Record<string, string>).__UKAR_TOKEN : undefined)
  if (!token) return rawUrl
  const url = new URL(rawUrl, window.location.origin)
  url.searchParams.set('token', token)
  return url.toString()
}

export interface SSESubscription {
  unsubscribe: () => void
}

/** Live swarm worker-event stream (GET /swarm/events). Backward-compatible. */
export function subscribeSwarmEvents(workerId: string, onMessage: (event: SwarmEvent) => void): SSESubscription {
  const handle = createEventStream<SwarmEvent>(
    `/swarm/events?worker_id=${encodeURIComponent(workerId)}`,
    { onMessage },
  )
  return { unsubscribe: () => handle.close() }
}

/** One A2A message pushed from the broker to an agent's topic. */
export interface AgentMessage {
  payload: string
  source: string
}

/**
 * Live A2A message stream for an agent (GET /tools/agent.receive). Used by the
 * Agents view and the MISSION-CONTROL console identity (Wave 4).
 */
export function subscribeAgentMessages(agentId: string, onMessage: (msg: AgentMessage) => void): SSESubscription {
  const handle = createEventStream<AgentMessage>(
    `/tools/agent.receive?agent_id=${encodeURIComponent(agentId)}`,
    { onMessage },
  )
  return { unsubscribe: () => handle.close() }
}

/** Kind of activity shown in the Mission Control feed (mockup Atividade). */
export type ConsoleEventKind = 'a2a' | 'card' | 'gate' | 'deploy'

/**
 * A normalized console activity event. There is no unified server stream for
 * these yet; Wave 2 (CD-WEB-020) composes them from subscribeAgentMessages plus
 * polling, using createEventStream as the transport primitive.
 */
export interface ConsoleEvent {
  kind: ConsoleEventKind
  at: number
  who?: string
  text: string
}
