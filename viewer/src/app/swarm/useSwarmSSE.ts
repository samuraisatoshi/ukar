"use client";

/**
 * Live swarm subscription hook — a thin React adapter over `SwarmFeed`.
 *
 * All lifecycle/reconnect logic lives in the framework-free `SwarmFeed`
 * controller (unit-tested in lib/swarmFeed.test.ts). Here we only wire its
 * collaborators to the browser (fetch, EventSource, the wall clock) and mirror
 * its emitted state into React state.
 */

import { useEffect, useState } from "react";
import {
  SwarmFeed,
  type EventSourceLike,
  type SwarmConnection,
  type SwarmFeedState,
} from "@/lib/swarmFeed";
import { type WorkerState } from "@/lib/swarm";

export { RECONNECT_MS } from "@/lib/swarmFeed";

export interface SwarmFeedView {
  workers: WorkerState[];
  connection: SwarmConnection;
}

/**
 * Wraps a browser EventSource in the controller's transport-agnostic
 * `EventSourceLike`, keeping DOM event types out of the pure controller.
 */
function browserSource(workerId: string): EventSourceLike {
  const es = new EventSource(`/api/swarm/events?worker_id=${encodeURIComponent(workerId)}`);
  const like: EventSourceLike = {
    onopen: null,
    onmessage: null,
    onerror: null,
    close: () => es.close(),
  };
  es.onopen = () => like.onopen?.(undefined);
  es.onmessage = (ev) => like.onmessage?.({ data: ev.data });
  es.onerror = () => like.onerror?.(undefined);
  return like;
}

export function useSwarmSSE(): SwarmFeedView {
  const [state, setState] = useState<SwarmFeedState>({ workers: {}, connection: "connecting" });

  useEffect(() => {
    const feed = new SwarmFeed({
      fetchSnapshot: async () => {
        const res = await fetch("/api/swarm/snapshot", { cache: "no-store" });
        return res.ok ? ((await res.json()) as Record<string, unknown>) : {};
      },
      createSource: browserSource,
      now: () => Date.now(),
      onChange: setState,
    });
    void feed.start();
    return () => feed.stop();
  }, []);

  return { workers: Object.values(state.workers), connection: state.connection };
}
