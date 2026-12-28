import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { CoreClient } from "../coreClient.js";
import type { CallToolResult } from "@modelcontextprotocol/sdk/types.js";

function toResult(r: unknown): CallToolResult {
  return { content: [{ type: "text" as const, text: JSON.stringify(r) }] } as CallToolResult;
}

export const UKARCONFIG_TOOL_COUNT = 8;

const rolePatchSchema = z.object({
  role: z.string().optional(),
  provider: z.string(),
  model: z.string(),
  think: z.boolean().optional(),
  num_ctx: z.number().int().min(0).optional(),
});

/** Registers Ukar self-configuration and heterogeneous AI routing tools on `server` (ukar-code profile). */
export function registerUkarConfigTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "config.get",
    {
      description:
        "Get a single Ukar config setting by key. Valid keys: ollama_url, default_model, thinking_tier, tool_output_format, rag_enabled, max_context_tokens, docsummary_allow_cloud.",
      inputSchema: { key: z.string() },
    },
    fwd("config.get"),
  );

  server.registerTool(
    "config.set",
    {
      description: "Set an Ukar config key to a new value. Persisted to config/ukar.yaml.",
      inputSchema: { key: z.string(), value: z.string() },
    },
    fwd("config.set"),
  );

  server.registerTool(
    "config.list",
    {
      description: "List all Ukar configuration settings and their current values.",
      inputSchema: {},
    },
    fwd("config.list"),
  );

  server.registerTool(
    "config.reset",
    {
      description: "Reset an Ukar config key to its default value.",
      inputSchema: { key: z.string() },
    },
    fwd("config.reset"),
  );

  server.registerTool(
    "ai-config.get",
    {
      description:
        "Inspect the active declarative AI provider config (ai-providers.yaml): providers, wire protocols, all 9 canonical roles, and live readiness (never exposes secrets).",
      inputSchema: { config_path: z.string().optional() },
    },
    fwd("ai-config.get"),
  );

  server.registerTool(
    "ai-config.set-role",
    {
      description:
        "Assign heterogeneous per-role (provider, model) routing in ai-providers.yaml. Supports a single role (role+provider+model) or a batch map (roles) so different tasks use different providers and models simultaneously.",
      inputSchema: {
        config_path: z.string().optional(),
        default_provider: z.string().optional(),
        role: z.string().optional(),
        provider: z.string().optional(),
        model: z.string().optional(),
        think: z.boolean().optional(),
        num_ctx: z.number().int().min(0).optional(),
        roles: z.record(z.string(), rolePatchSchema).optional(),
      },
    },
    fwd("ai-config.set-role"),
  );

  server.registerTool(
    "ai-config.set-provider",
    {
      description:
        "Add or update a provider backend in ai-providers.yaml (kinds: ollama, ollama_cloud, openai_compat, xai_responses, opencode_zen, gemini_api, cli_headless). Never pass inline api_key — use api_key_env and store secrets in ~/.ukar/env (0600).",
      inputSchema: {
        config_path: z.string().optional(),
        name: z.string(),
        kind: z.enum([
          "ollama",
          "ollama_cloud",
          "openai_compat",
          "xai_responses",
          "opencode_zen",
          "gemini_api",
          "cli_headless",
        ]),
        base_url: z.string().optional(),
        api_key_env: z.string().optional(),
        protocol: z.string().optional(),
        command: z.string().optional(),
        args: z.array(z.string()).optional(),
        model_flag: z.string().optional(),
        system_flag: z.string().optional(),
        prompt_mode: z.enum(["stdin", "arg"]).optional(),
        default_model: z.string().optional(),
        keep_alive: z.string().optional(),
        timeout_sec: z.number().int().min(1).optional(),
      },
    },
    fwd("ai-config.set-provider"),
  );

  server.registerTool(
    "ai-config.validate",
    {
      description:
        "Validate ai-providers.yaml schema, check all 9 canonical roles resolve cleanly, and probe every referenced provider without exposing secrets or making paid API calls.",
      inputSchema: { config_path: z.string().optional() },
    },
    fwd("ai-config.validate"),
  );
}
