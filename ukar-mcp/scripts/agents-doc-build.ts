// Builds the text of the MCP resource ukar://agents from the canonical rule files (CD-AGENT-RULES-SINGLE-SOURCE).
// Pure: no I/O. The command scripts/gen-agents-doc.ts reads the files and writes the module.

export const AGENT_RULE_FILES = ["communication.md", "tools-routing.md", "kanban-lifecycle.md", "design.md", "git.md"] as const;

export const AGENTS_DOC_TITLE = "# Ukar — Agent Guide (canonical, on-demand)";

/** Joins the canonical files in the fixed order. The title line of each file is dropped. */
export function buildAgentsDoc(files: Readonly<Record<string, string>>): string {
  const parts = AGENT_RULE_FILES.map((name) => {
    const text = files[name];
    if (text === undefined) throw new Error(`agents-doc: the canonical file ${name} is missing`);
    return dropTitle(text).trim();
  });
  return `${AGENTS_DOC_TITLE}\n\n${parts.join("\n\n")}\n`;
}

function dropTitle(text: string): string {
  const lines = text.replace(/\r\n/g, "\n").split("\n");
  if (lines[0]?.startsWith("# ")) lines.shift();
  return lines.join("\n");
}

/** Renders the TypeScript module that exports the text, one line of the document for each line of source. */
export function renderAgentsDocModule(doc: string): string {
  const lines = doc.split("\n").map((l) => `  ${JSON.stringify(l)},`);
  return [
    "// GENERATED from docs/agent-rules/*.md by scripts/gen-agents-doc.ts. Do not edit by hand.",
    "// Edit the canonical files, then run: node scripts/gen-agents-doc.ts",
    "// Served as the MCP resource ukar://agents. It is read on demand, so it stays out of the session context.",
    "export const AGENTS_DOC = [",
    ...lines,
    '].join("\\n");',
    "",
  ].join("\n");
}
