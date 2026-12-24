/**
 * Tests for registerDeployTools: the tool deploy.manifest-patch and the mask warnings
 * (CD-DEPLOY-MANIFEST-SET-SA, task T03).
 *
 * The TypeScript layer holds no rule about accounts or secrets: the core does the work. The tool must exist, it must
 * forward the call as it is, and the texts must warn about the mask, because an agent reads them before it calls.
 */

import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, it, expect, vi } from "vitest";
import { z } from "zod";
import { registerDeployTools, DEPLOY_TOOL_COUNT } from "./deploy.js";
import { MANIFEST_PATCH_DESCRIPTION, MANIFEST_PATCH_OPS } from "./deploy_manifest_patch.js";
import { MANIFEST_RETIRE_DESCRIPTION, MANIFEST_RETIRE_REASON_MAX_BYTES } from "./deploy_manifest_retire.js";
import type { CoreClient } from "../coreClient.js";

interface Registered {
  description: string;
  inputSchema: z.ZodRawShape;
  handler: (input: unknown) => Promise<unknown>;
}

function setup(): { tools: Map<string, Registered>; callTool: ReturnType<typeof vi.fn> } {
  const callTool = vi.fn().mockResolvedValue({ ok: true });
  const client = { callTool, callToolGet: vi.fn(), health: vi.fn() } as unknown as CoreClient;
  const tools = new Map<string, Registered>();
  const server = new McpServer({ name: "test", version: "0.0.0" });
  vi.spyOn(server, "registerTool").mockImplementation(((
    name: string,
    config: { description?: string; inputSchema?: z.ZodRawShape },
    handler: Registered["handler"],
  ) => {
    tools.set(name, { description: config.description ?? "", inputSchema: config.inputSchema ?? {}, handler });
    return {} as never;
  }) as never);
  registerDeployTools(server, client);
  return { tools, callTool };
}

function patchTool(): Registered {
  const t = setup().tools.get("deploy.manifest-patch");
  if (!t) throw new Error("deploy.manifest-patch is not registered");
  return t;
}

describe("registerDeployTools", () => {
  it(`registers exactly ${DEPLOY_TOOL_COUNT} tools`, () => {
    expect(setup().tools.size).toBe(DEPLOY_TOOL_COUNT);
  });

  it("keeps the shallow account tool as it was", () => {
    expect(setup().tools.get("deploy.manifest-add-sa")?.description).toBe("Add a service account.");
  });
});

describe("deploy.manifest-patch", () => {
  it("is registered with the description of the module", () => {
    expect(patchTool().description).toBe(MANIFEST_PATCH_DESCRIPTION);
  });

  it("accepts each op, the two new ones included", () => {
    const schema = z.object(patchTool().inputSchema);
    expect(MANIFEST_PATCH_OPS).toContain("set-sa");
    expect(MANIFEST_PATCH_OPS).toContain("remove-sa");
    for (const op of MANIFEST_PATCH_OPS) {
      const r = schema.safeParse({ service: "core-api", env: "dev", op, value: { service_account: "a@p.iam" } });
      expect(r.success, op).toBe(true);
    }
  });

  it("refuses an op that the core does not know", () => {
    const schema = z.object(patchTool().inputSchema);
    const r = schema.safeParse({ service: "core-api", env: "dev", op: "replace-sa", value: {} });
    expect(r.success).toBe(false);
  });

  it("needs the service, the env, the op and the value", () => {
    const schema = z.object(patchTool().inputSchema);
    const ok = { service: "core-api", env: "dev", op: "set-sa", value: { service_account: "a@p.iam" } };
    for (const missing of ["service", "env", "op", "value"]) {
      const partial: Record<string, unknown> = { ...ok };
      delete partial[missing];
      expect(schema.safeParse(partial).success, missing).toBe(false);
    }
    expect(schema.safeParse(ok).success).toBe(true);
  });

  it("takes an optional boolean dry_run and nothing else for it", () => {
    const schema = z.object(patchTool().inputSchema);
    const base = { service: "core-api", env: "dev", op: "set-sa", value: { service_account: "a@p.iam" } };
    expect(schema.safeParse({ ...base, dry_run: true }).success).toBe(true);
    expect(schema.safeParse({ ...base, dry_run: false }).success).toBe(true);
    expect(schema.safeParse({ ...base, dry_run: "yes" }).success).toBe(false);
  });

  it("forwards the call to the core route as it is", async () => {
    const { tools, callTool } = setup();
    const input = { service: "core-api", env: "dev", op: "set-sa", value: { service_account: "a@p.iam" }, dry_run: true };
    await tools.get("deploy.manifest-patch")?.handler(input);
    expect(callTool).toHaveBeenCalledTimes(1);
    expect(callTool).toHaveBeenCalledWith("deploy.manifest-patch", input);
  });

  it("lists the same ops as the core handler", () => {
    const here = dirname(fileURLToPath(import.meta.url));
    const go = readFileSync(join(here, "..", "..", "..", "internal", "infra", "httpapi", "deploy", "manifest_patch.go"), "utf8");
    const core = new Set<string>();
    for (const m of go.matchAll(/^\tcase ((?:"[a-z-]+"(?:, )?)+):/gm)) {
      for (const op of m[1].matchAll(/"([a-z-]+)"/g)) core.add(op[1]);
    }
    expect([...core].sort()).toEqual([...MANIFEST_PATCH_OPS].sort());
  });

  it("says what each account op does, and what the dry run and the audit do", () => {
    const d = patchTool().description;
    expect(d).toContain("The op set-sa leaves exactly one account.");
    expect(d).toContain("The op remove-sa removes one account.");
    expect(d).toContain("It answers HTTP 422 when the account is not in the list.");
    expect(d).toContain("give the old list and the new list in the object change");
    expect(d).toContain("Pass dry_run true with set-sa or remove-sa to see the two lists and write nothing.");
    expect(d).toContain("A call to set-sa or remove-sa writes an audit entry.");
    expect(d).toContain("It answers HTTP 503 when the audit trail is not wired.");
  });

  it("says that the stored references stay and that this tool, not manifest-save, edits a manifest", () => {
    const d = patchTool().description;
    expect(d).toContain("The call loads the stored manifest, so the secret references stay as stored.");
    expect(d).toContain("Use this tool, not manifest-save, to edit a manifest.");
  });

  it("names every op in its description", () => {
    const d = patchTool().description;
    expect(d).toContain("Change one part of a manifest with one op.");
    expect(d).toContain(`Ops: ${MANIFEST_PATCH_OPS.join(", ")}.`);
    for (const op of MANIFEST_PATCH_OPS) expect(d, op).toContain(op);
  });

  it("gives the keys of the value for each op, as the core handler reads them", () => {
    const d = patchTool().description;
    expect(d).toContain("The field value is an object.");
    expect(d).toContain("The op add-env-var takes key, value and secret.");
    expect(d).toContain("The op add-flag takes name and enabled.");
    expect(d).toContain("The op add-iam takes member and role.");
    expect(d).toContain("The op add-service takes name and version.");
    expect(d).toContain("The op remove-env-var takes key.");
    expect(d).toContain("The op remove-flag takes name.");
    expect(d).toContain("The ops add-sa, set-sa and remove-sa take service_account.");
  });
});

describe("the mask warning", () => {
  it("is in the text of manifest-get", () => {
    const d = setup().tools.get("deploy.manifest-get")?.description ?? "";
    expect(d).toContain("Get a manifest by service+env.");
    expect(d).toContain("Secret env var values are masked as ***");
    expect(d).toContain("Do not save the output with manifest-save.");
    expect(d).toContain("deploy.manifest-patch");
  });

  it("is in the text of manifest-save", () => {
    const d = setup().tools.get("deploy.manifest-save")?.description ?? "";
    expect(d).toContain("Validate and persist a deployment manifest.");
    expect(d).toContain("The tool answers HTTP 422 when a secret env var holds the mask ***.");
    expect(d).toContain("Do not save that output.");
    expect(d).toContain("deploy.manifest-patch");
  });

  it("is in the text of manifest-patch", () => {
    expect(patchTool().description).toContain("secret references stay as stored");
  });
});

function retireTool(): Registered {
  const t = setup().tools.get("deploy.manifest-retire");
  if (!t) throw new Error("deploy.manifest-retire is not registered");
  return t;
}

const coreSource = (...parts: string[]): string =>
  readFileSync(join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..", "internal", ...parts), "utf8");

describe("deploy.manifest-retire", () => {
  it("is registered with the description of the module", () => {
    expect(retireTool().description).toBe(MANIFEST_RETIRE_DESCRIPTION);
  });

  it("needs the service, the env and the reason, and takes an optional boolean dry_run", () => {
    const schema = z.object(retireTool().inputSchema);
    const ok = { service: "core-api", env: "dev", reason: "replaced by web" };
    expect(schema.safeParse(ok).success).toBe(true);
    for (const missing of ["service", "env", "reason"]) {
      const partial: Record<string, unknown> = { ...ok };
      delete partial[missing];
      expect(schema.safeParse(partial).success, missing).toBe(false);
    }
    expect(schema.safeParse({ ...ok, dry_run: true }).success).toBe(true);
    expect(schema.safeParse({ ...ok, dry_run: false }).success).toBe(true);
    expect(schema.safeParse({ ...ok, dry_run: "yes" }).success).toBe(false);
  });

  it("forwards the call to the core route as it is", async () => {
    const { tools, callTool } = setup();
    const input = { service: "core-api", env: "dev", reason: "replaced by web", dry_run: true };
    await tools.get("deploy.manifest-retire")?.handler(input);
    expect(callTool).toHaveBeenCalledTimes(1);
    expect(callTool).toHaveBeenCalledWith("deploy.manifest-retire", input);
  });

  it("has the fields of the core request and a route in the core", () => {
    const go = coreSource("infra", "httpapi", "deploy", "manifest_retire.go");
    const body = /type manifestRetireReq struct \{([^}]*)\}/.exec(go)?.[1] ?? "";
    const core = [...body.matchAll(/`json:"([a-z_]+)"`/g)].map((m) => m[1]).sort();
    expect(core).toEqual(Object.keys(retireTool().inputSchema).sort());
    expect(coreSource("infra", "httpapi", "deploy", "manifest.go")).toContain('"POST /tools/deploy.manifest-retire"');
  });

  it("has the reason limit of the core", () => {
    const go = coreSource("domain", "deploy", "manifest_retire.go");
    expect(Number(/MaxRetireReasonLength = (\d+)/.exec(go)?.[1])).toBe(MANIFEST_RETIRE_REASON_MAX_BYTES);
    expect(retireTool().description).toContain(`The field reason is required and has 1 to ${MANIFEST_RETIRE_REASON_MAX_BYTES} bytes.`);
  });

  it("names the four steps in the order of the core", () => {
    const go = coreSource("domain", "deploy", "manifest_retire.go");
    const core = [...go.matchAll(/^\s+RetireStep\w+\s+RetireStep\s+=\s+"([a-z-]+)"/gm)].map((m) => m[1]);
    expect(core).toEqual(["archive", "delete-manifest", "remove-entity", "audit"]);
    expect(retireTool().description).toContain(`The call runs four steps in this order: ${core.join(", ")}.`);
  });

  it("says what the archive keeps and what the graph step removes", () => {
    const d = retireTool().description;
    expect(d).toContain("Retire a stale manifest.");
    expect(d).toContain("The archive step saves a copy of the manifest in a table that nobody can change.");
    expect(d).toContain("The copy keeps the secret references as stored.");
    expect(d).toContain("The remove-entity step removes the graph entity of the service and the edges of that entity.");
    expect(d).toContain("The entities of the secrets stay.");
    expect(d).toContain("The graph does not make the entity again, because the manifest is gone.");
  });

  it("names the field entity_ids of the core answer and the two entities of a static site", () => {
    const go = coreSource("infra", "httpapi", "deploy", "manifest_retire.go");
    expect(go).toContain('`json:"entity_ids"`');
    const d = retireTool().description;
    expect(d).toContain("The field entity_ids lists each entity that the call removes.");
    expect(d).toContain("A static site can have a hosting-site entity and an older service entity: the call removes both.");
  });

  it("says what each HTTP code means", () => {
    const d = retireTool().description;
    expect(d).toContain("It answers HTTP 422 when the reason is empty or too long.");
    expect(d).toContain("It answers HTTP 404 when the manifest does not exist.");
    expect(d).toContain("It answers HTTP 503 when the archive, the graph or the audit trail is not wired.");
    expect(d).toContain("The call changes nothing in that case.");
    expect(d).toContain("It answers HTTP 409 when a step fails.");
    expect(d).toContain("The text of the 409 says which step stopped and what is left.");
    expect(d).toContain("The call does not undo a step that ran.");
  });

  it("says what the dry run and the audit do, and how to finish a stopped retire", () => {
    const d = retireTool().description;
    expect(d).toContain("Pass dry_run true to see the steps, the entity and the edges, and write nothing.");
    expect(d).toContain("The dry run needs the same authority as a real call.");
    expect(d).toContain("remove the entity with icg.entity-delete.");
    expect(d).toContain("The field audit_recorded is false when the audit entry could not be written.");
    expect(d).toContain("The retire stays in that case.");
  });

  it("keeps each sentence at 20 words or fewer", () => {
    for (const s of retireTool().description.split(/(?<=\.)\s+/)) {
      expect(s.split(/\s+/).length, s).toBeLessThanOrEqual(20);
    }
  });
});

// CD-DEPLOY-SA-DRIFT-GATE: the live audit compares the service account, and the graph keeps the observed account.
describe("deploy.reverse-engineer and deploy.reconcile-graph, the service account", () => {
  const text = (name: string): string => {
    const t = setup().tools.get(name);
    if (!t) throw new Error(`${name} is not registered`);
    return t.description;
  };
  const sentences = [
    "It also reads the service account of the template and compares it with the accounts of the manifest.",
    "Any different account is a gap.",
    "Declaring a dedicated account while the live revision runs as the default account is a gap too.",
    "No account in the manifest gives a note and no gap.",
    "The notes are in the field notes of each service.",
  ];

  it("says how the audit compares the accounts", () => {
    const d = text("deploy.reverse-engineer");
    for (const s of sentences) expect(d).toContain(s);
  });

  it("keeps each new sentence at 20 words or fewer", () => {
    for (const s of sentences) expect(s.split(/\s+/).length, s).toBeLessThanOrEqual(20);
  });

  it("names the key that the core writes and the list that the core answers", () => {
    expect(text("deploy.reconcile-graph")).toContain("observed_service_account");
    expect(coreSource("domain", "deploy", "reverse_engineer.go")).toContain('"observed_service_account"');
    expect(coreSource("domain", "deploy", "reverse_engineer.go")).toContain('`json:"notes,omitempty"`');
  });
});
