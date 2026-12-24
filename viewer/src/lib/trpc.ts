/**
 * Browser-side typed tRPC client.
 *
 * `createTRPCReact<AppRouter>()` derives the fully-typed React hooks from the
 * server's router type. Only the *type* of AppRouter crosses the boundary —
 * no server code is bundled into the client.
 */

import { createTRPCReact } from "@trpc/react-query";
import type { AppRouter } from "@/server/routers/_app";

export const trpc = createTRPCReact<AppRouter>();
