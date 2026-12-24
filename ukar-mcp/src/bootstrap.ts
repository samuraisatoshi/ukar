/**
 * Shared boot sequence for every ukar-mcp profile entry point.
 *
 *   1. Build CoreClient (reads UKAR_CORE_URL from env, default :8080).
 *   2. Preflight GET /health. It is also the wire probe: an X-Ukar-Wire: v1 answer
 *      selects lean before the first tool call. Warn to stderr if down, but DO NOT crash, so the
 *   3. Create the profile's McpServer and connect over stdio.
 *
 * No business logic lives here.
 */

import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { CoreClient } from "./coreClient.js";
import { type Profile, SERVER_NAMES } from "./profiles.js";
import { createServer } from "./server.js";

/** Boots the MCP server for `profile` and connects it over stdio. */
export async function bootstrap(profile: Profile): Promise<void> {
  const name = SERVER_NAMES[profile];
  const client = new CoreClient();

  const healthy = await client.health();
  if (!healthy) {
    process.stderr.write(
      `[${name}] WARNING: ukar-core is not reachable at UKAR_CORE_URL. ` +
        "Tool calls will fail until the core server is running.\n",
    );
  }

  const server = createServer(client, profile);
  const transport = new StdioServerTransport();
  await server.connect(transport);
}

/** Runs bootstrap(profile) as a process entry point, exiting 1 on fatal error. */
export function run(profile: Profile): void {
  bootstrap(profile).catch((err: unknown) => {
    const msg = err instanceof Error ? err.message : String(err);
    process.stderr.write(`[${SERVER_NAMES[profile]}] Fatal: ${msg}\n`);
    process.exit(1);
  });
}
