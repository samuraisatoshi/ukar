/**
 * Root tRPC router for the viewer BFF. Aggregates feature routers and exports
 * the `AppRouter` type consumed by the browser client (CD-077).
 *
 * Server-only.
 */

import "server-only";
import { router } from "../trpc";
import { boardRouter } from "./board";
import { deployRouter } from "./deploy";

export const appRouter = router({
  board: boardRouter,
  deploy: deployRouter,
});

/** Type-only export — safe to import from client code (no runtime payload). */
export type AppRouter = typeof appRouter;
