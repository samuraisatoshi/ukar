/**
 * Server-only helpers for the swarm BFF proxy routes.
 *
 * The browser must NOT reach ukar-core directly: the core base URL and the
 * optional Bearer token are server-side secrets. These helpers resolve both so
 * the `/api/swarm/*` route handlers can forward requests to the core while the
 * client only ever speaks to its own origin.
 */

import "server-only";
import { resolveCoreURL } from "./coreClient";

/** Optional Bearer token for ukar-core (no-op on the loopback/dev bind). */
function coreToken(): string | undefined {
  const raw = process.env["UKAR_CORE_TOKEN"];
  const trimmed = raw?.trim();
  return trimmed && trimmed.length > 0 ? trimmed : undefined;
}

/** Auth headers for an ukar-core request — empty when no token is configured. */
export function coreAuthHeaders(): Record<string, string> {
  const token = coreToken();
  return token ? { Authorization: `Bearer ${token}` } : {};
}

/** Absolute ukar-core URL for a swarm path, preserving query params. */
export function coreSwarmURL(path: string, search: string = ""): string {
  return `${resolveCoreURL()}${path}${search}`;
}
