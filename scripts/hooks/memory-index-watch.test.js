// scripts/hooks/memory-index-watch.test.js — CD-MEMORY-OLLAMA-OPTIMIZER: the SessionStart hook that says when a memory rebuild is due.
// Run: `node scripts/hooks/memory-index-watch.test.js` (exit 0 = pass).
import assert from "node:assert";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { BUDGET_TOKENS, MAX_LINE_CHARS, findMemoryDir, linkedFiles, memoryDir } from "./memory-index-watch.js";

const HOOK = join(dirname(fileURLToPath(import.meta.url)), "memory-index-watch.js");
const made = [];

/** A home with a Claude folder and the memory folder of a project root. */
function project({ index, topics = [], root = "/proj/a" }) {
  const home = mkdtempSync(join(tmpdir(), "mem-watch-"));
  made.push(home);
  const claude = join(home, ".claude");
  const dir = memoryDir(root, claude);
  mkdirSync(dir, { recursive: true });
  if (index !== undefined) writeFileSync(join(dir, "MEMORY.md"), index);
  for (const t of topics) writeFileSync(join(dir, t), "---\nname: x\ndescription: y\nmetadata:\n  type: user\n---\nbody\n");
  return { home, claude, dir, root };
}

function run(p, input = { cwd: p.root }, extraEnv = { CLAUDE_CONFIG_DIR: p.claude }) {
  const res = spawnSync(process.execPath, [HOOK], {
    input: typeof input === "string" ? input : JSON.stringify(input),
    encoding: "utf8",
    timeout: 10000,
    env: { PATH: process.env.PATH, HOME: p.home, ...extraEnv },
  });
  assert.strictEqual(res.status, 0, `hook exit ${res.status}: ${res.stderr}`);
  return res.stdout;
}

/** The warning line of a run, or an empty text. */
function line(p, input, env) {
  const out = run(p, input, env);
  if (out === "") return "";
  const json = JSON.parse(out);
  assert.strictEqual(json.hookSpecificOutput.hookEventName, "SessionStart");
  return json.hookSpecificOutput.additionalContext;
}

/** A text of exactly n characters in lines of at most 100 characters, with no file name in it. */
function textOf(n) {
  let out = "";
  while (out.length + 100 <= n) out += `${"x".repeat(99)}\n`;
  const rest = n - out.length;
  return rest > 0 ? out + "y".repeat(rest - 1) + "\n" : out;
}

function treeHash(root) {
  const h = createHash("sha256");
  const walk = (d) => {
    for (const name of readdirSync(d).sort()) {
      const path = join(d, name);
      const st = statSync(path);
      h.update(`${path}:${st.isDirectory() ? "dir" : st.size}:${st.isDirectory() ? 0 : st.mtimeMs}`);
      if (st.isDirectory()) walk(path);
      else h.update(readFileSync(path));
    }
  };
  walk(root);
  return h.digest("hex");
}

let n = 0;
function test(name, fn) {
  fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

test("it is silent when the project has no memory folder", () => {
  const p = project({ index: "x", root: "/proj/other" });
  assert.strictEqual(run(p, { cwd: "/proj/a" }), "");
});

test("it is silent when the index is small and each memory file has a line, in the plain shape", () => {
  const p = project({ index: "# Memory index\n\n- a.md — first\n- b.md — second\n", topics: ["a.md", "b.md"] });
  assert.strictEqual(run(p), "");
});

test("it is silent for the link shape and for a mix of both shapes", () => {
  const link = project({ index: "- [a](a.md) — first\n- [b](b.md) — second\n", topics: ["a.md", "b.md"] });
  const mixed = project({ index: "- [a](a.md) — first\n- b.md — second\n", topics: ["a.md", "b.md"] });
  assert.strictEqual(run(link), "");
  assert.strictEqual(run(mixed), "");
});

test("it warns above 90% of the token budget and not at 90%", () => {
  const limit = Math.floor(0.9 * BUDGET_TOKENS); // 2160 tokens = 8640 characters
  assert.strictEqual(run(project({ index: textOf(limit * 4) })), "");
  const warn = line(project({ index: textOf(limit * 4 + 1) }));
  assert.ok(warn.startsWith("Memory index: a rebuild is due (2161 of 2400 tokens, 90%)"), warn);
});

test("it warns on a line over 120 characters and not on a line of 120", () => {
  assert.strictEqual(run(project({ index: `${"z".repeat(MAX_LINE_CHARS)}\n` })), "");
  const warn = line(project({ index: `ok\n${"z".repeat(MAX_LINE_CHARS + 1)}\nok\n` }));
  assert.ok(warn.includes("1 line is over 120 characters"), warn);
  assert.ok(line(project({ index: `${"z".repeat(130)}\n${"w".repeat(130)}\n` })).includes("2 lines are over 120 characters"));
});

test("it counts the characters of a line and not its bytes", () => {
  // 4,500 two-byte characters: 9,000 bytes would be 2,250 tokens, and 4,500 characters are 1,125 tokens.
  const text = `${"é".repeat(100)}\n`.repeat(45);
  assert.strictEqual(run(project({ index: text })), "");
  // A line of 121 two-byte characters is over the limit by characters.
  assert.ok(line(project({ index: `${"é".repeat(121)}\n` })).includes("1 line is over"));
});

test("it warns when a memory file has no line, with the right grammar", () => {
  const one = project({ index: "- a.md — x\n", topics: ["a.md", "b.md"] });
  assert.ok(line(one).includes("1 memory file has no line in the index"), line(one));
  const two = project({ index: "- a.md — x\n", topics: ["a.md", "b.md", "c.md"] });
  assert.ok(line(two).includes("2 memory files have no line in the index"), line(two));
});

test("MEMORY.md, a dot file and a file that is not markdown are not memory files", () => {
  const p = project({ index: "- a.md — x\n", topics: ["a.md", ".hidden.md", "notes.txt", "MEMORY.md.bak"] });
  assert.strictEqual(run(p), "");
});

test("it gives one line with every reason, as JSON for SessionStart", () => {
  const index = `${textOf(8700)}${"q".repeat(130)}\n`;
  const p = project({ index, topics: ["lost.md"] });
  const out = run(p);
  const json = JSON.parse(out);
  const text = json.hookSpecificOutput.additionalContext;
  assert.strictEqual(Object.keys(json).join(), "hookSpecificOutput");
  assert.ok(!text.includes("\n"), "the warning is one line");
  for (const part of ["tokens", "1 line is over 120 characters", "1 memory file has no line in the index", "memory_index-rebuild without confirm"]) {
    assert.ok(text.includes(part), `${part} in ${text}`);
  }
});

test("a rebuild makes the warning go away with nothing to clear", () => {
  const p = project({ index: `${textOf(9000)}`, topics: ["a.md", "b.md"] });
  assert.ok(line(p).includes("a rebuild is due"));
  writeFileSync(join(p.dir, "MEMORY.md"), "# Memory index\n\n- a.md — first\n- b.md — second\n"); // what a rebuild writes
  assert.strictEqual(run(p), "");
});

test("it writes nothing, not in the memory folder and not anywhere else in the home", () => {
  const p = project({ index: `${textOf(9000)}`, topics: ["a.md", "lost.md"] });
  const before = treeHash(p.home);
  assert.ok(line(p) !== "");
  assert.strictEqual(treeHash(p.home), before);
});

test("it ends in under 100 ms for a folder of 90 memory files, node start included", () => {
  const topics = Array.from({ length: 90 }, (_, i) => `feedback-memory-${String(i).padStart(3, "0")}.md`);
  const index = topics.map((t) => `- ${t} — a hook of about forty characters`).join("\n") + "\n";
  const p = project({ index, topics });
  const times = [];
  for (let i = 0; i < 7; i++) {
    const start = process.hrtime.bigint();
    run(p);
    times.push(Number(process.hrtime.bigint() - start) / 1e6);
  }
  assert.ok(Math.min(...times) < 100, `the best of 7 runs took ${Math.min(...times).toFixed(0)} ms: ${times.map((t) => t.toFixed(0)).join(", ")}`);
});

test("its code imports only fs, os, path and url, and it starts no process and uses no network, model or core", () => {
  const source = readFileSync(HOOK, "utf8");
  const code = source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const imports = [...code.matchAll(/from\s+"([^"]+)"/g)].map((m) => m[1]).sort();
  assert.deepStrictEqual(imports, ["node:fs", "node:os", "node:path", "node:url"]);
  for (const banned of ["child_process", "spawn", "execSync", "execFile", "fetch(", "http", "net.", "socket", "XMLHttpRequest", "WebSocket", "ollama", "embed", "6583", "curl", "writeFile", "appendFile", "mkdir", "unlink", "rename", "rmSync"]) {
    assert.ok(!code.toLowerCase().includes(banned.toLowerCase()), `the code of the hook must not hold ${banned}`);
  }
});

test("it never blocks a session: a bad input, an empty input and an index that cannot be read end in silence and exit 0", () => {
  const p = project({ index: textOf(9000) });
  // A bad input is ignored, and the project is still found by CLAUDE_PROJECT_DIR: the hook works with no input at all.
  assert.ok(line(p, "not json", { CLAUDE_CONFIG_DIR: p.claude, CLAUDE_PROJECT_DIR: p.root }).includes("a rebuild is due"));
  assert.strictEqual(run(p, "", { CLAUDE_CONFIG_DIR: p.claude }), ""); // no root that has a memory folder
  const broken = project({});
  mkdirSync(join(broken.dir, "MEMORY.md")); // a folder where the index should be
  assert.strictEqual(run(broken), "");
  const noIndex = project({ topics: ["a.md"] });
  assert.strictEqual(run(noIndex), "");
});

test("the project is the root of the session: CLAUDE_PROJECT_DIR first, then cwd, and never a parent folder", () => {
  const p = project({ index: textOf(9000), root: "/proj/a" });
  assert.ok(line(p, { cwd: "/elsewhere" }, { CLAUDE_CONFIG_DIR: p.claude, CLAUDE_PROJECT_DIR: "/proj/a" }).includes("a rebuild is due"));
  assert.ok(line(p, { cwd: "/proj/a" }).includes("a rebuild is due"));
  assert.strictEqual(run(p, { cwd: "/proj/a/sub" }), "", "a subfolder is not the project");
  assert.strictEqual(run(p, { cwd: "/proj" }), "", "a parent folder is not the project");
  assert.strictEqual(run(p, { cwd: "/" }), "");
});

test("it finds the memory folder in ~/.claude when CLAUDE_CONFIG_DIR is not set", () => {
  const p = project({ index: textOf(9000) });
  assert.ok(line(p, { cwd: p.root }, {}).includes("a rebuild is due"));
});

test("the memory folder of a root follows the naming of Claude Code", () => {
  assert.strictEqual(memoryDir("/Users/alice/Documents/x_y z", "/c"), "/c/projects/-Users-alice-Documents-x-y-z/memory");
  assert.strictEqual(memoryDir("/a\u{1F600}b", "/c"), "/c/projects/-a--b/memory"); // a character outside the BMP has two UTF-16 units
  const p = project({ index: "x" });
  assert.strictEqual(findMemoryDir([undefined, "", "/nope", p.root], p.claude), p.dir);
  assert.strictEqual(findMemoryDir([], p.claude), "");
});

test("the two shapes are read as in the Go package: the same table of lines", () => {
  const index = ["# Index", "- [a](a.md) — link", "- b.md — plain", "* c.md — star", "  - d.md — indented", "- e.txt — not markdown", "- sub/f.md — a folder",
    "- /etc/g.md — absolute", "- https://x/p.md — a site", "- [x] done h.md", "prose i.md in a sentence", "- [site](https://example.com/page.md)", "- [dir](sub/j.md)", "- ab.md — x"].join("\n");
  assert.deepStrictEqual([...linkedFiles(index)].sort(), ["a.md", "ab.md", "b.md", "c.md", "d.md"]);
});

for (const d of made) rmSync(d, { recursive: true, force: true });
process.stdout.write(`${n} tests passed\n`);
