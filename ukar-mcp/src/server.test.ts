import { describe, expect, it } from "vitest";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { type CoreClient } from "./coreClient.js";
import {
  isProfile,
  PROFILE_TOOL_COUNTS,
  type Profile,
  registerProfile,
  SERVER_NAMES,
} from "./profiles.js";
import { createServer } from "./server.js";

// A minimal McpServer stand-in that records the names passed to registerTool.
// register*Tools only call registerTool at registration time (the CoreClient is
// captured for use inside handlers), so a dummy client is safe here.
function spyServer(): { names: string[]; server: McpServer } {
  const names: string[] = [];
  const fake = {
    registerTool: (name: string) => {
      names.push(name);
    },
  };
  return { names, server: fake as unknown as McpServer };
}

const dummyClient = {} as CoreClient;
const PROFILES: Profile[] = ["code", "infra", "data", "all", "core", "security"];

describe("multi-MCP profiles (EP-005)", () => {
  it("registers exactly the expected tool count per profile", () => {
    for (const p of PROFILES) {
      const { names, server } = spyServer();
      registerProfile(server, dummyClient, p);
      expect(names.length, `profile ${p}`).toBe(PROFILE_TOOL_COUNTS[p]);
      // No duplicate tool names within a server.
      expect(new Set(names).size, `profile ${p} unique`).toBe(names.length);
    }
  });

  it("each profile contains its expected tool prefixes", () => {
    const mustContain: Record<Profile, string[]> = {
      code: ["domainmap.", "vault.", "handoff.", "lsp.", "agent."],
      infra: ["iac.", "deploy.", "pipeline.", "gradle."],
      data: ["rag.", "json.", "yaml.", "toml.", "xml.", "plist."],
      all: [
        "domainmap.",
        "rag.",
        "iac.",
        "deploy.",
        "json.",
        "pipeline.",
        "config.",
        "workspace.resolve-path",
        "ref.read",
        "doc.summarize",
        "security.surface-check",
        "azure-pipeline-",
      ],
      kanban: ["kanban."],
      security: ["security.surface-check", "security.api-key-", "release.preflight", "release.push", "github.pr-create", "github.repo-harden"],
      workspace: ["workspace."],
      system: ["system."],
      core: ["kanban.manage", "ontology.manage", "cardtask.manage", "context.pack", "knowledge.search"],
    };
    for (const p of PROFILES) {
      const { names, server } = spyServer();
      registerProfile(server, dummyClient, p);
      const nameSet = new Set(names);
      for (const prefix of mustContain[p]) {
        expect(
          [...nameSet].some((n) => n.startsWith(prefix)),
          `profile ${p} missing tools with prefix "${prefix}"`,
        ).toBe(true);
      }
    }
  });

  it("all ≤ sum of the three focused profiles (deduplication allowed)", () => {
    // 'all' may register fewer tools than code+infra+data combined because
    // some tool names appear in multiple focused profiles and are deduplicated.
    expect(PROFILE_TOOL_COUNTS.all).toBeLessThanOrEqual(
      PROFILE_TOOL_COUNTS.code + PROFILE_TOOL_COUNTS.infra + PROFILE_TOOL_COUNTS.data,
    );
    expect(PROFILE_TOOL_COUNTS.all).toBeGreaterThan(0);
    expect(PROFILE_TOOL_COUNTS.core).toBeGreaterThanOrEqual(20);
    expect(PROFILE_TOOL_COUNTS.core).toBeLessThanOrEqual(30);
  });



  it("maps each profile to its server name", () => {
    expect(SERVER_NAMES).toMatchObject({
      code: "ukar-code",
      infra: "ukar-infra",
      data: "ukar-data",
      all: "ukar-mcp",
      kanban: "ukar-kanban",
      security: "ukar-security",
      core: "ukar-core-lean",
    });
  });

  it("isProfile narrows valid strings and rejects junk", () => {
    expect(isProfile("code")).toBe(true);
    expect(isProfile("all")).toBe(true);
    expect(isProfile("nope")).toBe(false);
  });

  it("createServer builds a server for every profile without throwing", () => {
    for (const p of PROFILES) {
      expect(() => createServer(dummyClient, p)).not.toThrow();
    }
    // Default profile is "all" (back-compat).
    expect(() => createServer(dummyClient)).not.toThrow();
  });
});
