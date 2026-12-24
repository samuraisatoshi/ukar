#!/usr/bin/env node
// Checks that every `mcp__ukar-<server>__<tool>` name in command files is a tool the UKAR MCP
// registers. Source of truth: the `registerTool("<name>"` calls in ukar-mcp/src/tools/*.ts.
// The server part is not checked. A tool registered by a helper instead of a literal name is not seen,
// so pass only the command files you want to check. CD-SWARM-OPENCODE-V2-API.
// Claude Code spells `swarm.run-seal` as `swarm_run-seal`: the first `_` stands for the first `.`.
import { readFileSync, readdirSync } from 'node:fs';
import { join, resolve } from 'node:path';

const REF = /mcp__ukar-[a-z]+__([A-Za-z0-9_-]+)/g;
const REGISTER = /registerTool\(\s*"([^"]+)"/g;

export function registeredTools(root) {
  const dir = join(root, 'ukar-mcp', 'src', 'tools');
  const names = new Set();
  for (const f of readdirSync(dir).filter((n) => n.endsWith('.ts'))) {
    for (const m of readFileSync(join(dir, f), 'utf8').matchAll(REGISTER)) names.add(m[1]);
  }
  return names;
}

export function dotted(claudeName) {
  const i = claudeName.indexOf('_');
  return i < 0 ? claudeName : `${claudeName.slice(0, i)}.${claudeName.slice(i + 1)}`;
}

// Returns [{ file, ref, reason }] for every reference that is not a registered tool.
export function checkFiles(root, files) {
  const tools = registeredTools(root);
  if (tools.size === 0) throw new Error(`no registerTool("...") found under ${root}/ukar-mcp/src/tools`);
  const problems = [];
  for (const file of files) {
    for (const [ref, tool] of readFileSync(file, 'utf8').matchAll(REF)) {
      if (!tools.has(dotted(tool))) problems.push({ file, ref, reason: `no registered tool ${dotted(tool)}` });
    }
  }
  return problems;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const [rootArg, ...fileArgs] = process.argv.slice(2);
  if (!rootArg || fileArgs.length === 0) {
    console.error('usage: verify-command-tool-refs.mjs <repo-root> <command.md>...');
    process.exit(2);
  }
  const files = fileArgs.map((f) => resolve(f));
  const problems = checkFiles(resolve(rootArg), files);
  for (const p of problems) console.error(`${p.file}: ${p.ref}: ${p.reason}`);
  console.log(`${files.length} file(s) checked, ${problems.length} unknown tool name(s)`);
  process.exit(problems.length ? 1 : 0);
}
