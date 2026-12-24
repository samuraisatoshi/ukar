import { subscribeAgentMessages, type SSESubscription, type ConsoleEvent } from './sse'
import { KanbanAPI } from './kanban'
import type { CardStatus } from './types'

export interface ActivityFeedOptions {
  /** session_id to subscribe to for live a2a messages — omitted when no agent is online for this workspace. */
  agentId?: string
  /** Card-diff poll interval in ms (default 6000). */
  pollMs?: number
}

export interface ActivityFeedHandle {
  close: () => void
}

/**
 * Composes the Mission Control "Atividade" stream (CD-WEB-020) from two real
 * sources, as there is no unified server-side event bus yet: a2a via a true
 * SSE subscription (subscribeAgentMessages), card via a bounded polling diff
 * over doing+review (never the full board). gate/deploy kinds are left
 * unimplemented on purpose — this workspace has no running deploy pipeline
 * (see CD-WEB-019's Deploy gates tile), so fabricating events for them would
 * misrepresent the system.
 */
export function startActivityFeed(onEvent: (e: ConsoleEvent) => void, opts: ActivityFeedOptions = {}): ActivityFeedHandle {
  const { agentId, pollMs = 6000 } = opts
  let closed = false
  let seeded = false
  let known = new Map<string, CardStatus>()

  let a2a: SSESubscription | null = null
  if (agentId) {
    a2a = subscribeAgentMessages(agentId, msg => {
      onEvent({ kind: 'a2a', at: Date.now(), who: msg.source, text: msg.payload })
    })
  }

  const pollCards = async (): Promise<void> => {
    if (closed) return
    try {
      const [doing, review] = await Promise.all([
        KanbanAPI.listCards({ status: 'doing' }),
        KanbanAPI.listCards({ status: 'review' }),
      ])
      const current = new Map<string, CardStatus>()
      for (const c of [...doing, ...review]) current.set(c.ID, c.Status)

      if (!seeded) {
        // First poll only establishes the baseline — emitting "entrou em X" for
        // every pre-existing card would fabricate activity that never happened.
        seeded = true
      } else {
        for (const [id, status] of current) {
          const prev = known.get(id)
          if (prev === undefined) onEvent({ kind: 'card', at: Date.now(), who: id, text: `entrou em ${status}` })
          else if (prev !== status) onEvent({ kind: 'card', at: Date.now(), who: id, text: `${prev} → ${status}` })
        }
        for (const [id, prevStatus] of known) {
          if (!current.has(id)) onEvent({ kind: 'card', at: Date.now(), who: id, text: `saiu de ${prevStatus}` })
        }
      }
      known = current
    } catch {
      /* transient network hiccup — try again next tick */
    }
  }

  void pollCards()
  const timer = setInterval(() => void pollCards(), pollMs)

  return {
    close(): void {
      closed = true
      clearInterval(timer)
      a2a?.unsubscribe()
    },
  }
}

const MAX_SINGLETON_EVENTS = 50

let singletonHandle: ActivityFeedHandle | null = null
let singletonEvents: ConsoleEvent[] = []
const singletonListeners = new Set<(events: ConsoleEvent[]) => void>()

/**
 * Module-level singleton over startActivityFeed. Mission Control's component
 * is destroyed and recreated on every route change (kb-app-shell's render
 * switch returns a different element per case), which would otherwise reset
 * the accumulated event history to empty each time the user navigates back —
 * confirmed as a real, confusing bug (CD-WEB-MISSIONCONTROL-ACTIVITY-PERSIST).
 * The underlying a2a subscription + card-diff poll start once per page
 * lifetime (first subscriber) and keep running for every later
 * mount/unmount; only a real page reload clears `singletonEvents`.
 */
export function subscribeActivityFeed(
  onEvents: (events: ConsoleEvent[]) => void,
  opts: ActivityFeedOptions = {},
): () => void {
  singletonListeners.add(onEvents)
  onEvents(singletonEvents)

  if (!singletonHandle) {
    singletonHandle = startActivityFeed(e => {
      singletonEvents = [e, ...singletonEvents].slice(0, MAX_SINGLETON_EVENTS)
      singletonListeners.forEach(l => l(singletonEvents))
    }, opts)
  }

  return () => {
    singletonListeners.delete(onEvents)
  }
}

export type { ConsoleEvent, ConsoleEventKind } from './sse'
