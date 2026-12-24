/**
 * Contract MCP tool definitions (EP-CONTRACT-GOV) — forwards POST
 * /tools/contract.* to ukar-core. Thin forwards only.
 *
 * subscribe/unsubscribe/dependents-list (D2), changelog (D3), register/get/
 * list (D1), gate-check (D4).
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
  return {
    content: [{ type: "text" as const, text: JSON.stringify(r) }],
  } as CallToolResult;
}

/** Number of contract.* tools registered. */
export const CONTRACT_TOOL_COUNT = 8;

/** Registers all contract.* tools on `server`. */
export function registerContractTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, input as Record<string, unknown>));

  server.registerTool(
    "contract.subscribe",
    {
      description:
        "Register the caller's workspace (or an explicit dependent_workspace_id, group-" +
        "authorized) as a dependent of a canonical contract. Idempotent — subscribing " +
        "twice does not duplicate the registration. Once subscribed, the workspace " +
        "receives an automatic A2A notification whenever the contract's owner registers " +
        "a new version.",
      inputSchema: {
        contract_id: z.string().describe("Canonical contract ID to depend on"),
        dependent_workspace_id: z.string().optional().describe(
          "Workspace to register as dependent (default: caller's own workspace). " +
          "Cross-workspace only allowed orchestrator→component within the same group.",
        ),
        dependent_domain: z.string().describe(
          "Feature/domain within the dependent workspace that actually consumes the contract " +
          "(free-form, workspace-specific vocabulary). Required — unlike dependent_workspace_id, " +
          "there is no 'caller's own domain' to default from.",
        ),
      },
    },
    fwd("contract.subscribe"),
  );

  server.registerTool(
    "contract.unsubscribe",
    {
      description: "Remove the caller's workspace (or an explicit dependent_workspace_id) as a dependent of a canonical contract. Idempotent.",
      inputSchema: {
        contract_id: z.string(),
        dependent_workspace_id: z.string().optional(),
        dependent_domain: z.string().describe("Domain that was passed to contract.subscribe — required to identify which subscription to remove"),
      },
    },
    fwd("contract.unsubscribe"),
  );

  server.registerTool(
    "contract.dependents-list",
    {
      description: "List every workspace registered as a dependent of a canonical contract.",
      inputSchema: {
        contract_id: z.string().describe("Canonical contract ID to list dependents for"),
      },
    },
    fwd("contract.dependents-list"),
  );

  server.registerTool(
    "contract.changelog",
    {
      description:
        "Return the full append-only version history of a canonical contract. It has one entry " +
        "per published version, with its content_hash, breaking flag, notes, and timestamp. " +
        "Slim response (metadata only, not full content per version).",
      inputSchema: {
        contract_id: z.string().describe("Canonical contract ID to fetch the changelog for"),
      },
    },
    fwd("contract.changelog"),
  );

  server.registerTool(
    "contract.register",
    {
      description:
        "Register or update a canonical contract (REST API, event schema, gRPC, SDK package, " +
        "or data taxonomy) — idempotent by content hash. Registering identical content twice " +
        "is a no-op (no version bump, no notification). A real content change requires " +
        "declared_bump; only the contract's owner_workspace_id may register changes. When the " +
        "change is applied, every registered dependent workspace receives an automatic A2A " +
        "notification.",
      inputSchema: {
        owner_workspace_id: z.string().describe("Workspace authoritative for this contract"),
        owner_domain: z.string().describe(
          "Feature/domain within owner_workspace_id that actually produces the contract " +
          "(free-form, workspace-specific vocabulary). Correctable on later registrations — " +
          "unlike owner_workspace_id, which is immutable once set.",
        ),
        contract_type: z.enum(["rest-api", "event-schema", "grpc", "sdk-package", "data-taxonomy"]),
        vault_path: z.string().describe("Vault-relative path of the canonical document — also serves as the contract's stable ID"),
        content: z.string().describe("Full text content to hash and version"),
        declared_bump: z.enum(["major", "minor", "patch"]).optional().describe("Required when the content actually changed; ignored on first registration or no-op"),
        breaking: z.boolean().optional().describe("Whether this version breaks backward compatibility"),
        notes: z.string().optional(),
        linked_symbol_fqn: z.string().optional().describe("Optional code-level FQN correlate, consumed by the evolution gate (contract.gate-check)"),
        required_env: z.record(z.string(), z.array(z.string())).optional().describe(
          "Env var keys REQUIRED per logical target service (e.g. {\"core-api\": [\"SENDGRID_API_KEY\"]}). " +
          "Consumed by deploy.preflight as the blocking contract-required-env check. Participates in " +
          "the content hash: changing it is a content change (declared_bump + changelog + evolution " +
          "gate). Omitted = keep stored declaration; explicit {} clears it.",
        ),
      },
    },
    fwd("contract.register"),
  );

  server.registerTool(
    "contract.get",
    {
      description: "Retrieve a canonical contract by ID (its vault_path).",
      inputSchema: {
        contract_id: z.string().describe("Contract ID (== vault_path used at registration)"),
      },
    },
    fwd("contract.get"),
  );

  server.registerTool(
    "contract.list",
    {
      description: "List canonical contracts, filtered by owner_workspace_id or contract_type (exactly one required).",
      inputSchema: {
        owner_workspace_id: z.string().optional(),
        contract_type: z.enum(["rest-api", "event-schema", "grpc", "sdk-package", "data-taxonomy"]).optional(),
      },
    },
    fwd("contract.list"),
  );

  server.registerTool(
    "contract.gate-check",
    {
      description:
        "Evaluate the evolution gate (deterministic domain-map/dependents evidence, EP-CONTRACT-GOV) " +
        "for a contract ON DEMAND, before calling contract.register — e.g. before opening a PR. " +
        "breaking is your HYPOTHETICAL declared severity: 'if I register this as breaking=<value>, " +
        "would the gate block me?' Returns exactly one of two outcomes. blocked=true means the domain " +
        "map or registered dependents PROVE a real consumer would be affected by a change you declared " +
        "as non-breaking. The evidence[] field lists who is affected. The suggested_version and plan fields explain the fix. " +
        "advisory_only=true means the gate itself will not block registration. There are two possible causes. " +
        "First, there is no proof of impact (no linked_symbol_fqn, no correlation found, no registered dependents, or " +
        "the change is a no-op). Second, you already correctly declared breaking=true. In the second " +
        "case, evidence[] may still be non-empty. If so, real consumers exist and still need a deprecation/" +
        "notification plan, even though the gate does not block a correctly-declared breaking change.",
      inputSchema: {
        contract_id: z.string().describe("Contract ID (== vault_path used at registration)"),
        breaking: z.boolean().optional().describe(
          "Your hypothetical declared severity for the next registration (default: false). Does not " +
          "mutate anything — this is a dry-run query only.",
        ),
      },
    },
    fwd("contract.gate-check"),
  );
}
