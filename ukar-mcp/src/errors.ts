/**
 * Maps ukar-core HTTP error responses to MCP tool error results.
 *
 * MCP tool errors are returned in-band as CallToolResult with isError=true,
 * not as protocol-level JSON-RPC errors. This lets clients display the error
 * message inline rather than throwing.
 *
 * Contract: never leak secrets (DSN, API keys, tokens) in error messages.
 * The core handles credentials; this layer only sees HTTP status + body text.
 */

/** Shape of an MCP tool error result (subset of CallToolResult). */
export interface McpToolError {
  isError: true;
  content: Array<{ type: "text"; text: string }>;
}

/**
 * Type-guard: returns true when val is a McpToolError produced by this module.
 */
export function isMcpToolError(val: unknown): val is McpToolError {
  return (
    typeof val === "object" &&
    val !== null &&
    "isError" in val &&
    (val as { isError: unknown }).isError === true &&
    "content" in val
  );
}

/**
 * Converts an HTTP error response from ukar-core into a MCP tool error.
 *
 * Status mapping:
 *   501          → "not supported" (federate / language not wired)
 *   409          → the core message verbatim (e.g. ErrTypeCheckRequired)
 *   4xx          → client error with status code
 *   5xx          → server error with status code
 */
export function coreStatusToMcpError(status: number, message: string): McpToolError {
  let text: string;
  if (status === 501) {
    text = "not supported by this ukar-core installation";
  } else if (status === 409) {
    text = message.length > 0 ? message : `conflict (HTTP 409)`;
  } else if (status >= 400 && status < 500) {
    text = `request error (HTTP ${status.toString()})${message.length > 0 ? ": " + message : ""}`;
  } else {
    text = `server error (HTTP ${status.toString()})${message.length > 0 ? ": " + message : ""}`;
  }
  return { isError: true, content: [{ type: "text", text }] };
}

/**
 * Wraps a network or timeout error into a McpToolError. The raw cause message
 * is included (it contains no credentials) so the user can diagnose
 * connectivity issues.
 */
export function networkErrorToMcpError(cause: unknown): McpToolError {
  const msg =
    cause instanceof Error ? cause.message : String(cause);
  return {
    isError: true,
    content: [{ type: "text", text: `network error connecting to ukar-core: ${msg}` }],
  };
}
