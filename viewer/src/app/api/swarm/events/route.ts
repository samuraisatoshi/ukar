/**
 * BFF proxy: GET /api/swarm/events?worker_id=<id> → ukar-core SSE stream.
 *
 * Pass-through proxy for a single worker's Server-Sent Events. The upstream
 * body is streamed verbatim to the browser (no buffering) so the live feed is
 * not delayed; the server-side Bearer token is injected and never exposed. The
 * upstream connection is aborted when the client disconnects.
 */

import { coreAuthHeaders, coreSwarmURL } from "@/server/swarmProxy";

export const dynamic = "force-dynamic";

export async function GET(req: Request): Promise<Response> {
  const workerId = new URL(req.url).searchParams.get("worker_id")?.trim();
  if (!workerId) {
    return Response.json({ error: "worker_id is required" }, { status: 400 });
  }

  const search = `?worker_id=${encodeURIComponent(workerId)}`;
  let upstream: Response;
  try {
    upstream = await fetch(coreSwarmURL("/swarm/events", search), {
      headers: { ...coreAuthHeaders(), Accept: "text/event-stream" },
      cache: "no-store",
      signal: req.signal,
    });
  } catch {
    return Response.json({ error: "ukar-core unreachable" }, { status: 502 });
  }

  if (!upstream.ok || !upstream.body) {
    return Response.json({ error: "swarm stream unavailable" }, { status: 502 });
  }

  return new Response(upstream.body, {
    status: 200,
    headers: {
      "Content-Type": "text/event-stream",
      "Cache-Control": "no-cache, no-transform",
      Connection: "keep-alive",
    },
  });
}
