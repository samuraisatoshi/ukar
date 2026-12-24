import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { checkFiles, dotted, registeredTools } from './verify-command-tool-refs.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');

test('dotted maps the Claude spelling to the registered name', () => {
  assert.equal(dotted('swarm_run-seal'), 'swarm.run-seal');
  assert.equal(dotted('kanban_card-create'), 'kanban.card-create');
});

test('the registry holds the swarm and kanban tools', () => {
  const tools = registeredTools(root);
  for (const name of ['swarm.start', 'swarm.run-seal', 'swarm.status', 'kanban.card-create']) assert.ok(tools.has(name), name);
});

test('the swarm-start command names only registered tools', () => {
  assert.deepEqual(checkFiles(root, [join(root, '.claude', 'commands', 'swarm-start-ukar.md')]), []);
});

test('an unregistered tool name is reported', () => {
  const file = join(mkdtempSync(join(tmpdir(), 'cmdrefs-')), 'bad.md');
  writeFileSync(file, 'Call `mcp__ukar-kanban__swarm_start`, then `mcp__ukar-kanban__env-create` and `mcp__ukar-code__agent-spawn`.');
  const problems = checkFiles(root, [file]);
  assert.deepEqual(problems.map((p) => p.reason), ['no registered tool env-create', 'no registered tool agent-spawn']);
});
