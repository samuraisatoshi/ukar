/**
 * Next App-Router handler bridging HTTP ⇄ tRPC for the viewer BFF.
 *
 * The browser tRPC client posts to `/api/trpc/*`; this fetch adapter builds a
 * fresh context (one CoreClient per request) and dispatches to the appRouter.
 */

import { fetchRequestHandler } from "@trpc/server/adapters/fetch";
import { appRouter } from "@/server/routers/_app";
import { createContext } from "@/server/trpc";

function handler(req: Request): Promise<Response> {
  return fetchRequestHandler({
    endpoint: "/api/trpc",
    req,
    router: appRouter,
    createContext,
  });
}

export { handler as GET, handler as POST };
