/**
 * tRPC server initialisation for the viewer BFF.
 *
 * The context carries a per-request `CoreClient`, the only dependency the
 * routers need to reach ukar-core. Routers hold no business logic; they shape
 * the core's responses into stable viewer DTOs.
 *
 * Server-only module.
 */

import "server-only";
import { initTRPC, TRPCError } from "@trpc/server";
import superjson from "superjson";
import { CoreClient, CoreError } from "./coreClient";

/** Per-request context. */
export interface Context {
  core: CoreClient;
}

/** Builds a fresh context (one CoreClient per request). */
export function createContext(): Context {
  return { core: new CoreClient() };
}

const t = initTRPC.context<Context>().create({
  transformer: superjson,
});

export const router = t.router;
export const publicProcedure = t.procedure;

/**
 * Maps a CoreError to a tRPC error, preserving intent:
 *   - 404                       → NOT_FOUND
 *   - 422                       → BAD_REQUEST (validation/governance)
 *   - 0 (transport) / 5xx / etc → INTERNAL_SERVER_ERROR (ukar-core unreachable
 *                                 or failed)
 * The message is the core's already-sanitised text — no secrets are added.
 */
export function coreErrorToTRPC(err: unknown): TRPCError {
  if (err instanceof CoreError) {
    const code =
      err.status === 404
        ? "NOT_FOUND"
        : err.status === 422
          ? "BAD_REQUEST"
          : "INTERNAL_SERVER_ERROR";
    return new TRPCError({ code, message: err.message, cause: err });
  }
  const message = err instanceof Error ? err.message : "unexpected error";
  return new TRPCError({ code: "INTERNAL_SERVER_ERROR", message });
}
