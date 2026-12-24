/**
 * BFF proxy: GET /api/swarm/snapshot → ukar-core GET /swarm/snapshot.
 *
 * Forwards the worker status map to the browser, injecting the server-side
 * Bearer token. The core URL and token never reach the client. A core failure
 * surfaces as a 502 with a fixed message — the core's raw body is not relayed.
 */

import { coreAuthHeaders, coreSwarmURL } from "@/server/swarmProxy";

export const dynamic = "force-dynamic";

export async function GET(): Promise<Response> {
  let upstream: Response;
  try {
    upstream = await fetch(coreSwarmURL("/swarm/snapshot"), {
      headers: coreAuthHeaders(),
      cache: "no-store",
    });
  } catch {
    return Response.json({ error: "ukar-core unreachable" }, { status: 502 });
  }

  if (!upstream.ok) {
    return Response.json({ error: "swarm snapshot unavailable" }, { status: 502 });
  }

  const body = await upstream.text();
  return new Response(body, {
    status: 200,
    headers: { "Content-Type": "application/json", "Cache-Control": "no-store" },
  });
}
