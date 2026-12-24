// Writes src/resources/agents-doc.ts from docs/agent-rules/*.md (CD-AGENT-RULES-SINGLE-SOURCE).
// Run from ukar-mcp: node scripts/gen-agents-doc.ts
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { AGENT_RULE_FILES, buildAgentsDoc, renderAgentsDocModule } from "./agents-doc-build.ts";

const here = dirname(fileURLToPath(import.meta.url));
const rulesDir = join(here, "..", "..", "docs", "agent-rules");
const target = join(here, "..", "src", "resources", "agents-doc.ts");

const files: Record<string, string> = {};
for (const name of AGENT_RULE_FILES) files[name] = readFileSync(join(rulesDir, name), "utf8");

writeFileSync(target, renderAgentsDocModule(buildAgentsDoc(files)));
console.log(`wrote ${target}`);
