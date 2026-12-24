/**
 * Azure credential management MCP tools.
 *
 * Tools (4):
 *   credential.status  — Check validity of configured credential (PAT/SSH/MSAL)
 *   credential.rotate  — Initiate credential rotation (instructions or device flow)
 *   credential.test    — Active connectivity test against ADO/Azure with latency
 *   credential.store   — Persist a credential value into the managed store
 *
 * Storage: default backend is the OS keychain (service "ukar-core"), never env
 * vars by default — UKAR_CREDENTIAL_BACKEND=env is an opt-in exception for
 * headless CI/CD pipelines without keychain access.
 * Security: credential.status/rotate/test never accept or return a raw
 * credential value (masked previews only). credential.store DOES accept a raw
 * value (that is its purpose — writing it into the managed store) but never
 * echoes it back; the value is zeroed from the request as soon as it is
 * written.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";
import { z } from "zod";
import { type CoreClient, type CoreResult } from "../coreClient.js";
import { isMcpToolError } from "../errors.js";

function toResult(r: CoreResult): CallToolResult {
  if (isMcpToolError(r)) {
    return { isError: true, content: r.content } as CallToolResult;
  }
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

const CRED_TYPE_DESC = "Credential type: pat | ssh | msal";

/** Number of tools registered by registerAzureCredTools. */
export const AZURECRED_TOOL_COUNT = 4;

/** Registers Azure credential management tools on `server`. */
export function registerAzureCredTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  server.registerTool(
    "credential.status",
    {
      description:
        "Check the current validity of a configured Azure credential. " +
        "Reads from the managed store (OS keychain by default, service \"ukar-core\"; " +
        "UKAR_CREDENTIAL_BACKEND=env opts into env vars for headless CI/CD). " +
        "Returns masked_value, valid, expires_at, and message. Raw values are never exposed.",
      inputSchema: {
        type: z.enum(["pat", "ssh", "msal"]).describe(CRED_TYPE_DESC),
      },
    },
    fwd("credential.status"),
  );

  server.registerTool(
    "credential.rotate",
    {
      description:
        "Initiate credential rotation. " +
        "PAT: returns instructions to create a new PAT in ADO settings. " +
        "SSH: generates a new ED25519 key pair, writes private key to UKAR_SSH_KEY_PATH (0600), returns public key. " +
        "MSAL: initiates OAuth2 device flow, returns verification_uri and user_code. " +
        "Credentials are never accepted as input.",
      inputSchema: {
        type: z.enum(["pat", "ssh", "msal"]).describe(CRED_TYPE_DESC),
      },
    },
    fwd("credential.rotate"),
  );

  server.registerTool(
    "credential.test",
    {
      description:
        "Actively test ADO/Azure connectivity with the configured credential. " +
        "PAT: calls ADO /_apis/connectionData and measures latency. " +
        "SSH: validates key format and fingerprint. " +
        "MSAL: calls MS Graph /me and measures latency. " +
        "Returns ok, latency_ms, org_name/user_name, and message.",
      inputSchema: {
        type: z.enum(["pat", "ssh", "msal"]).describe(CRED_TYPE_DESC),
      },
    },
    fwd("credential.test"),
  );

  server.registerTool(
    "credential.store",
    {
      description:
        "Persist a credential value into the managed store (OS keychain by default, " +
        "service \"ukar-core\"). account is a free-form key, e.g. \"pat/example-org\" " +
        "or \"ssh/example-org\" (the latter stores a file PATH, not key bytes). " +
        "The value is never echoed back — only a masked preview is returned.",
      inputSchema: {
        account: z.string().min(1).describe('Storage account key, e.g. "pat/example-org"'),
        value: z.string().min(1).describe("Raw credential value to store — never logged or returned"),
      },
    },
    fwd("credential.store"),
  );
}
