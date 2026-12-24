/**
 * Configuration for ukar-mcp.
 *
 * All config is read from environment variables; no secrets are hard-coded or
 * logged. The MCP process attaches to an already-running ukar-core instance —
 * it never starts the core itself (which requires Postgres + Ollama).
 */

/** Base URL of the ukar-core HTTP server. Override via UKAR_CORE_URL. */
export const UKAR_CORE_URL: string =
  process.env["UKAR_CORE_URL"] ?? "http://localhost:6583";
