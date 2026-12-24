/**
 * CD-TOOLNAME-HOST-FORMATS — the JS twin must agree with the Go core on every
 * vector in internal/domain/toolname/testdata/vectors.json, and the gate
 * messages must name both spellings.
 */
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";
import { parseToolName, formatToolName, spellBoth, annotateToolNames } from "./ukar-tool-ref.js";

const here = dirname(fileURLToPath(import.meta.url));
const vectors = JSON.parse(
  readFileSync(resolve(here, "../../internal/domain/toolname/testdata/vectors.json"), "utf8"),
);

test("both spellings parse to the same reference and convert both ways", () => {
  assert.ok(vectors.valid.length > 0);
  for (const v of vectors.valid) {
    assert.deepEqual(parseToolName(v.claude), { server: v.server, tool: v.tool });
    assert.deepEqual(parseToolName(v.opencode), { server: v.server, tool: v.tool });
    assert.equal(formatToolName(parseToolName(v.opencode), "claude-code"), v.claude);
    assert.equal(formatToolName(parseToolName(v.claude), "opencode"), v.opencode);
    assert.deepEqual(spellBoth(v.claude), { claudeCode: v.claude, opencode: v.opencode });
  }
});

test("a name it does not recognise is refused, never guessed", () => {
  assert.ok(vectors.invalid.length > 0);
  for (const name of vectors.invalid) {
    assert.throws(() => parseToolName(name), /not a recognised MCP tool name/, `name ${JSON.stringify(name)}`);
  }
  assert.throws(() => parseToolName(undefined), /not a recognised/);
  assert.throws(() => formatToolName({ server: "ukar-code", tool: "file_read" }, "vscode"), /unknown host/);
});

test("the kanban gate message names the tool in both spellings", () => {
  const message =
    "Crie cardtasks antes de escrever código:\n" +
    '  mcp__ukar-kanban__cardtask_decompose card_id="CD-XXX"\n' +
    '  mcp__ukar-kanban__cardtask_move id="CD-XXX-T01" to="doing"';
  const out = annotateToolNames(message);
  assert.match(out, /mcp__ukar-kanban__cardtask_decompose \(OpenCode: ukar-kanban_cardtask_decompose\) card_id=/);
  assert.match(out, /mcp__ukar-kanban__cardtask_move \(OpenCode: ukar-kanban_cardtask_move\) id=/);
});

test("annotation is idempotent, keeps punctuation, skips globs and non-MCP names", () => {
  const once = annotateToolNames("use mcp__ukar-code__file_read-section.");
  assert.equal(once, "use mcp__ukar-code__file_read-section (OpenCode: ukar-code_file_read-section).");
  assert.equal(annotateToolNames(once), once);
  assert.equal(annotateToolNames("all mcp__ukar-code__file_* tools and Bash"), "all mcp__ukar-code__file_* tools and Bash");
  assert.equal(annotateToolNames(undefined), undefined);
});
