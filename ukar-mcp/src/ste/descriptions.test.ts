// Every MCP tool description and parameter description follows the ASD-STE100 sentence rules
// (CD-UKAR-STE100-DEFAULT, CT-STE-08). A new text that breaks a rule fails this test. There is no allow list.
// Report of all violations: STE_REPORT=/path/report.json npx vitest run src/ste/descriptions.test.ts
import { writeFileSync } from "node:fs";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { describe, expect, it } from "vitest";
import type { CoreClient } from "../coreClient.js";
import { registerProfile, type Profile } from "../profiles.js";
import { lint } from "./lint.js";

const PROFILES: Profile[] = ["code", "infra", "data", "all", "kanban", "workspace", "system", "security", "core"];

interface Text {
  where: string;
  text: string;
}

/** Collects the description of each tool and of each parameter of its input schema. */
export function collectTexts(): Text[] {
  const seen = new Map<string, Text[]>();
  const fake = {
    registerTool: (name: string, config: { description?: string; inputSchema?: unknown }) => {
      if (seen.has(name)) return;
      const texts: Text[] = [];
      if (config?.description) texts.push({ where: name, text: config.description });
      const schema = config?.inputSchema as { shape?: unknown } | undefined;
      const shape = (schema && typeof schema === "object" && schema.shape ? schema.shape : schema) as Record<string, { description?: string }> | undefined;
      if (shape && typeof shape === "object") {
        for (const [param, field] of Object.entries(shape)) {
          if (field && typeof field === "object" && typeof field.description === "string") {
            texts.push({ where: `${name}.${param}`, text: field.description });
          }
        }
      }
      seen.set(name, texts);
    },
  };
  for (const p of PROFILES) registerProfile(fake as unknown as McpServer, {} as CoreClient, p);
  return [...seen.values()].flat();
}

function violationsOf(texts: Text[]): { where: string; sentence: string; words: number; reason: string }[] {
  const out: { where: string; sentence: string; words: number; reason: string }[] = [];
  for (const t of texts) {
    const r = lint(t.text);
    for (const v of r.violations) {
      const s = r.sentences[v.index];
      out.push({ where: t.where, sentence: s.text, words: s.words, reason: v.reason });
    }
  }
  return out;
}

describe("MCP tool descriptions follow ASD-STE100", () => {
  const texts = collectTexts();
  const violations = violationsOf(texts);

  it("enumerates the descriptions of every tool", () => {
    expect(texts.length).toBeGreaterThan(500);
  });

  it("has no sentence over its word limit and no Portuguese", () => {
    if (process.env.STE_REPORT) {
      writeFileSync(process.env.STE_REPORT, JSON.stringify({ texts: texts.length, violations }, null, 2));
    }
    const lines = violations.map((v) => `${v.where} [${v.reason}, ${v.words} words]: ${v.sentence.slice(0, 120)}`);
    expect(lines).toEqual([]);
  });
});
