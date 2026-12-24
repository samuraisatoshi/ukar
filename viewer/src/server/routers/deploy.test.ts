import { describe, expect, it, vi } from "vitest";
import { TRPCError } from "@trpc/server";
import { appRouter } from "./_app";
import { toManifestRefs, toPipelineDTO } from "./deploy";
import { CoreClient, CoreError } from "../coreClient";

const CORE_PIPELINE = {
  ID: "pl-001",
  Service: "ukar-core",
  Env: "staging",
  Status: "running",
  Stage: "deploy",
  Version: "1.2.3",
  History: [
    { Status: "pending", Stage: "preflight", At: "2026-05-30T00:00:00Z", Note: "queued" },
    { Status: "running", Stage: "deploy", At: "2026-05-30T00:01:00Z", Note: "" },
  ],
};

const CORE_GATES = [
  { Stage: "deploy", Name: "smoke-test", Status: "passed", Evidence: "report#42" },
  { Stage: "verify", Name: "canary", Status: "pending", Evidence: "" },
];

describe("toPipelineDTO", () => {
  it("merges status + gates into the camelCase DTO", () => {
    const dto = toPipelineDTO(CORE_PIPELINE, CORE_GATES);
    expect(dto).toMatchObject({ id: "pl-001", service: "ukar-core", env: "staging", stage: "deploy", version: "1.2.3" });
    expect(dto.history).toHaveLength(2);
    expect(dto.history[0]).toEqual({ status: "pending", stage: "preflight", at: "2026-05-30T00:00:00Z", note: "queued" });
    expect(dto.gates[0]).toEqual({ stage: "deploy", name: "smoke-test", status: "passed", evidence: "report#42" });
  });

  it("tolerates null History and null gates", () => {
    const dto = toPipelineDTO({ ID: "pl-x", History: null }, null);
    expect(dto.history).toEqual([]);
    expect(dto.gates).toEqual([]);
  });
});

describe("toManifestRefs", () => {
  it("maps only service/env and drops any extra (secret-bearing) fields", () => {
    const refs = toManifestRefs([
      { Service: "svc", Env: "prod", EnvVars: [{ Name: "TOKEN", Value: "super-secret" }] },
    ]);
    expect(refs).toEqual([{ service: "svc", env: "prod" }]);
    // The mapped output carries no env-var / secret payload.
    expect(JSON.stringify(refs)).not.toContain("super-secret");
  });
});

describe("deploy.* procedures", () => {
  it("deploy.pipeline returns the merged DTO from a mocked coreClient", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockImplementation(async (name: string) =>
      name === "deploy.pipeline-status" ? CORE_PIPELINE : CORE_GATES,
    );
    const caller = appRouter.createCaller({ core });
    const dto = await caller.deploy.pipeline({ id: "pl-001" });
    expect(dto.gates).toHaveLength(2);
    expect(dto.status).toBe("running");
  });

  it("propagates a core error as a tRPC error", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockRejectedValue(new CoreError(404, "pipeline not found"));
    const caller = appRouter.createCaller({ core });
    const err = await caller.deploy.pipeline({ id: "nope" }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(TRPCError);
    expect((err as TRPCError).code).toBe("NOT_FOUND");
  });

  it("deploy.manifests maps the list without exposing secrets", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockResolvedValue([
      { Service: "ukar-core", Env: "staging", EnvVars: [{ Name: "PAT", Value: "leak-me" }] },
    ]);
    const caller = appRouter.createCaller({ core });
    const refs = await caller.deploy.manifests({ env: "staging" });
    expect(refs).toEqual([{ service: "ukar-core", env: "staging" }]);
    expect(JSON.stringify(refs)).not.toContain("leak-me");
  });
});
