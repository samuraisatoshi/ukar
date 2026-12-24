/**
 * Terraform HCL MCP tool definitions — forwards POST /tools/terraform.* to ukar-core.
 *
 * Schemas mirror the request DTOs in internal/infra/httpapi/terraform_hcl.go.
 * Zero business logic: each handler is a thin callTool forward.
 *
 * Tools (7):
 *   terraform.list         — list all blocks in a .tf file
 *   terraform.get          — read an attribute from a block
 *   terraform.set          — update an attribute in a block
 *   terraform.add-resource — append a new block to a .tf file
 *   terraform.validate     — validate HCL structural syntax
 *   terraform.vars-get     — read a key from .tfvars
 *   terraform.vars-set     — write a key to .tfvars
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

/** Number of tools registered by registerTerraformHCLTools. */
export const TERRAFORM_HCL_TOOL_COUNT = 7;

/** Registers all terraform.* tools on `server`. */
export function registerTerraformHCLTools(server: McpServer, client: CoreClient): void {
  const fwd =
    (tool: string) =>
    async (input: unknown): Promise<CallToolResult> =>
      toResult(await client.callTool(tool, (input ?? {}) as Record<string, unknown>));

  const tool = (
    name: string,
    description: string,
    inputSchema: z.ZodRawShape,
  ): void => {
    server.registerTool(name, { description, inputSchema }, fwd(name));
  };

  tool(
    "terraform.list",
    "List all top-level blocks in a Terraform .tf file. " +
      "Token-efficient: shows block type, labels, and line range without loading attribute values. " +
      "Use this before terraform.get to discover available blocks. " +
      "Works with any .tf file: main.tf, variables.tf, outputs.tf, providers.tf.",
    {
      file: z.string().describe("Absolute or relative path to a .tf file"),
    },
  );

  tool(
    "terraform.get",
    "Read a specific attribute from a block in a .tf file using dot-notation reference. " +
      "Format: '<blockType>.<label1>.<label2>.<attrKey>' for resources/data, " +
      "'<blockType>.<label>.<attrKey>' for variable/output/module/provider, " +
      "'<blockType>.<attrKey>' for terraform/locals. " +
      "Omit the attr segment to retrieve all block attributes. " +
      "Examples: 'resource.google_compute_instance.my_vm.machine_type', 'variable.project_id.default', 'locals.region'.",
    {
      file: z.string().describe("Path to the .tf file"),
      block_ref: z
        .string()
        .describe("Dot-notation block reference, e.g. resource.google_compute_instance.my_vm.machine_type"),
    },
  );

  tool(
    "terraform.set",
    "Update an existing attribute in a .tf block in-place. " +
      "The block_ref identifies the block and attribute (dot-notation). " +
      "The new_value is the raw HCL value (e.g. '\"us-central1\"' for strings, 'true' for booleans). " +
      "Strings must include surrounding quotes. Returns 404 if the attribute does not exist.",
    {
      file: z.string().describe("Path to the .tf file"),
      block_ref: z
        .string()
        .describe("Dot-notation reference including attribute, e.g. resource.google_compute_instance.my_vm.machine_type"),
      new_value: z
        .string()
        .describe("New HCL value (raw). Include quotes for strings: '\"n1-standard-2\"'"),
    },
  );

  tool(
    "terraform.add-resource",
    "Append a new HCL block to a .tf file. " +
      "Supports any block type: resource, variable, output, locals, module, provider, data, terraform. " +
      "Attributes are a JSON object of key→raw-HCL-value pairs. " +
      "String values must include surrounding quotes: {\"region\": \"\\\"us-central1\\\"\"}. " +
      "Creates the file if it does not exist.",
    {
      file: z.string().describe("Path to the .tf file to append to"),
      block_type: z
        .string()
        .describe("HCL block type: resource, variable, output, locals, module, data, provider, terraform"),
      labels: z
        .array(z.string())
        .optional()
        .describe("Block labels: 2 for resource/data (type + name), 1 for variable/output/module/provider, 0 for locals/terraform"),
      attributes: z
        .record(z.string(), z.string())
        .optional()
        .describe("JSON object of attribute key→raw HCL value pairs"),
    },
  );

  tool(
    "terraform.validate",
    "Validate the structural HCL syntax of a .tf file. " +
      "Checks brace balance, block header format, and heredoc boundaries. " +
      "Does NOT validate provider schemas, resource types, or variable references — " +
      "use the terraform CLI for semantic validation after terraform init.",
    {
      file: z.string().describe("Path to the .tf file to validate"),
    },
  );

  tool(
    "terraform.vars-get",
    "Read a variable value from a Terraform .tfvars file by key. " +
      "Returns the raw HCL value as written in the file. " +
      "Omit key to list all variables in the file.",
    {
      file: z.string().describe("Path to the .tfvars file"),
      key: z
        .string()
        .optional()
        .describe("Variable key to read. Omit to list all variables."),
    },
  );

  tool(
    "terraform.vars-set",
    "Write or update a variable in a Terraform .tfvars file. " +
      "If the key exists, its value is replaced in-place. " +
      "If the key does not exist, it is appended. " +
      "String values must include surrounding quotes: '\"my-project\"'. " +
      "Creates the file if it does not exist.",
    {
      file: z.string().describe("Path to the .tfvars file (created if absent)"),
      key: z.string().describe("Variable key to set"),
      value: z
        .string()
        .describe("Raw HCL value. Strings need quotes: '\"my-project\"'. Numbers/booleans: '42', 'true'."),
    },
  );
}
