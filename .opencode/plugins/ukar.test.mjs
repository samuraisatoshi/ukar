/**
 * Tests for .opencode/plugins/ukar.ts, OpenCode V2 contract (CD-OPENCODE-V2-PLUGIN-LOAD).
 *
 * Run with: node --experimental-strip-types --test .opencode/plugins/ukar.test.mjs
 * (ukar.ts uses only erasable type syntax, so Node's type stripping loads it.)
 *
 * The V2 host calls default.setup(ctx) and the plugin registers hooks on ctx;
 * these tests call setup with fake hook registries and then invoke the hooks the
 * way the host does. A fresh module instance per scenario (cache-busting query)
 * because UKAR_CORE_REPO is read once at module load.
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { mkdtempSync, mkdirSync, writeFileSync, existsSync, readFileSync, utimesSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// Session and inbox files stay out of ~/.config/ukar; no core listens on this
// port, so a fetch fails unless the test stubs it.
process.env.UKAR_CONFIG_DIR = mkdtempSync(join(tmpdir(), "ukar-plugin-test-"));
process.env.UKAR_ADDR = "127.0.0.1:6599";

const PLUGIN_PATH = new URL("./ukar.ts", import.meta.url).pathname;
const REAL_REPO_PATH = new URL("../..", import.meta.url).pathname.replace(/\/$/, "");

async function loadPlugin({ repo, directory = "/fake-project" } = {}) {
  const prev = process.env.UKAR_CORE_REPO;
  if (repo === undefined) delete process.env.UKAR_CORE_REPO;
  else process.env.UKAR_CORE_REPO = repo;
  try {
    const mod = await import(`${pathToFileURL(PLUGIN_PATH).href}?t=${Date.now()}-${Math.random()}`);
    const hooks = { tool: {}, session: {} };
    const ctx = {
      location: { directory },
      tool: { hook: async (name, cb) => { hooks.tool[name] = cb; return { dispose: async () => {} }; } },
      session: { hook: async (name, cb) => { hooks.session[name] = cb; return { dispose: async () => {} }; } },
    };
    const cleanup = await mod.default.setup(ctx);
    return { definition: mod.default, hooks, cleanup };
  } finally {
    if (prev === undefined) delete process.env.UKAR_CORE_REPO;
    else process.env.UKAR_CORE_REPO = prev;
  }
}

/** Runs the tool hook for one conversation; returns { blocked, message }. */
async function callTool(hooks, tool, input, sessionID = "ses_test") {
  try {
    await hooks.tool["execute.before"]({ tool, sessionID, input });
    return { blocked: false };
  } catch (err) {
    return { blocked: true, message: err.message };
  }
}

async function withFetchStub(handler, fn) {
  const original = globalThis.fetch;
  globalThis.fetch = handler;
  try { return await fn(); } finally { globalThis.fetch = original; }
}

const tick = (ms = 30) => new Promise((r) => setTimeout(r, ms));

// A stand-in core that records every roster announce and inbox drain, and
// answers a drain with the messages queued for that exact agent_id.
function coreStub({ inbox = {} } = {}) {
  const announces = [];
  const drains = [];
  const handler = async (url, init) => {
    const body = init?.body ? JSON.parse(init.body) : {};
    if (String(url).includes("agent.roster-announce")) {
      announces.push(body);
      return { ok: true, json: async () => ({}) };
    }
    if (String(url).includes("agent.inbox-drain")) {
      drains.push(body);
      const messages = inbox[body.agent_id] ?? [];
      inbox[body.agent_id] = [];
      return { ok: true, json: async () => ({ messages }) };
    }
    return { ok: false, json: async () => ({}) };
  };
  return { announces, drains, handler };
}

// A fake ukar-core checkout whose shared modules record every call, so decisions
// are exercised without the live board.
function makeFakeRepo({ a2a = true } = {}) {
  const root = mkdtempSync(join(tmpdir(), "ukar-fake-repo-"));
  const lib = join(root, "scripts", "lib");
  mkdirSync(lib, { recursive: true });
  const record = "(globalThis.__ukarCalls ??= [])";
  writeFileSync(join(lib, "ukar-policy.js"), `
export function evaluatePolicy(event) {
  ${record}.push({ kind: "policy", event });
  const cmd = String(event.args?.command ?? "");
  if (cmd.includes("BOOM")) throw new Error("stub crash");
  return cmd.includes("FORBID") ? [{ id: "stub.forbid", message: "forbidden by stub" }] : [];
}
export function evaluateWarnings(event) {
  return String(event.args?.command ?? "").includes("WARNME") ? [{ id: "stub.warn", message: "just a nudge" }] : [];
}
`);
  writeFileSync(join(lib, "ukar-kanban-gate.js"), `
export async function resolveWorkspaceId({ cwd }) {
  (globalThis.__ukarCalls ??= []).push({ kind: "ws", cwd });
  return cwd.startsWith("/proj-with-card") ? "ws-card" : "ws-nocard";
}
export async function checkGate({ workspaceId }) {
  ${record}.push({ kind: "gate", workspaceId });
  return workspaceId === "ws-card" ? { allowed: true } : { allowed: false, message: "[stub.gate] No card in 'doing' status." };
}
`);
  writeFileSync(join(lib, "ukar-tool-ref.js"),
    `export * from ${JSON.stringify(pathToFileURL(join(REAL_REPO_PATH, "scripts", "lib", "ukar-tool-ref.js")).href)};\n`);
  if (a2a) {
    // The real delivery module and the real guard of the Claude Code hook, reached from the fake checkout.
    writeFileSync(join(lib, "ukar-a2a-inbox.js"),
      `export * from ${JSON.stringify(pathToFileURL(join(REAL_REPO_PATH, "scripts", "lib", "ukar-a2a-inbox.js")).href)};\n`);
    mkdirSync(join(root, "scripts", "hooks"), { recursive: true });
    writeFileSync(join(root, "scripts", "hooks", "a2a-guard.js"),
      `export { default } from ${JSON.stringify(pathToFileURL(join(REAL_REPO_PATH, "scripts", "hooks", "a2a-guard.js")).href)};\n`);
  }
  return root;
}

// ── The contract V2 enforces at load (the failure this card fixes) ──────────

test("default export is a definition object with an id and a setup function, not a bare factory", async () => {
  const { definition } = await loadPlugin({ repo: "/tmp/this-path-does-not-exist-ukar-core-xyz-test" });
  assert.equal(typeof definition, "object", "V2 rejects a function default export (Expected object at default)");
  assert.equal(typeof definition.id, "string");
  assert.ok(definition.id.length > 0);
  assert.equal(typeof definition.setup, "function");
});

test("setup registers both hooks and returns a cleanup function", async () => {
  const { hooks, cleanup } = await loadPlugin({ repo: makeFakeRepo() });
  assert.equal(typeof hooks.tool["execute.before"], "function");
  assert.equal(typeof hooks.session.context, "function");
  assert.equal(typeof cleanup, "function");
});

test("setup never throws on a context without hooks or location (a throw would leave no hooks at all)", async () => {
  const mod = await import(`${pathToFileURL(PLUGIN_PATH).href}?t=${Math.random()}`);
  await assert.doesNotReject(() => mod.default.setup({}));
  await assert.doesNotReject(() => mod.default.setup(undefined));
  await assert.doesNotReject(() => mod.default.setup({ location: { directory: "/x" }, tool: { hook: async () => { throw new Error("host refused"); } } }));
});

// ── Project directory comes from the location the host gives setup ────────────

test("the roster announce carries ctx.location.directory, not the server's start directory", async () => {
  const core = coreStub();
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-announce-check/app" });
    await hooks.session.context({ sessionID: "ses_first", system: [] });
    await hooks.session.context({ sessionID: "ses_first", system: [] });
    await callTool(hooks, "shell", { command: "ls" }, "ses_first");
    await tick(60);
    const mine = core.announces.filter((a) => a.session_id === "opencode-ses_first");
    assert.equal(mine.length, 1, "announced once, on the first hook of the conversation");
    assert.equal(mine[0].cwd, "/proj-announce-check/app");
    assert.notEqual(mine[0].cwd, process.cwd());
    assert.equal(mine[0].client, "opencode");
  });
});

test("two projects in one process: the same write is judged against each project's own directory", async () => {
  const repo = makeFakeRepo();
  const a = await loadPlugin({ repo, directory: "/proj-with-card/a" });
  const b = await loadPlugin({ repo, directory: "/proj-no-card/b" });
  assert.equal((await callTool(a.hooks, "write", { content: "x" })).blocked, false, "project with a doing card");
  const refused = await callTool(b.hooks, "write", { content: "x" });
  assert.equal(refused.blocked, true, "project without a doing card");
  assert.match(refused.message, /\[stub\.gate\] No card in 'doing'/);
});

// V2 tools pass paths relative to the project directory ("hello.txt"). Found on a
// throwaway V2 server: dirname("hello.txt") is "." and the gate asked the core
// about the workspace of "." instead of the project, refusing real writes.
test("a relative path from a V2 tool is resolved against the project directory before the policy and the gate", async () => {
  globalThis.__ukarCalls = [];
  const repo = makeFakeRepo();
  const { hooks } = await loadPlugin({ repo, directory: "/proj-with-card/x" });
  assert.equal((await callTool(hooks, "write", { path: "hello.txt", content: "x" })).blocked, false);
  assert.equal((await callTool(hooks, "edit", { path: "src/a.go" })).blocked, false);

  const gateCwds = globalThis.__ukarCalls.filter((c) => c.kind === "ws").map((c) => c.cwd);
  assert.ok(gateCwds.includes("/proj-with-card/x"), `gate cwds: ${gateCwds}`);
  assert.ok(gateCwds.includes("/proj-with-card/x/src"), `gate cwds: ${gateCwds}`);
  assert.ok(!gateCwds.includes("."), "the gate must never be asked about \".\"");
  const paths = globalThis.__ukarCalls.filter((c) => c.kind === "policy").map((c) => c.event.args.file_path);
  assert.deepEqual(paths, ["/proj-with-card/x/hello.txt", "/proj-with-card/x/src/a.go"]);

  const { hooks: noCard } = await loadPlugin({ repo, directory: "/proj-no-card/y" });
  assert.equal((await callTool(noCard, "write", { path: "hello.txt", content: "x" })).blocked, true);
  assert.equal((await callTool(noCard, "write", { path: "/proj-with-card/x/abs.go" })).blocked, false,
    "an absolute path stays absolute and still locates its own workspace");
});

// ── System prompt identity ────────────────────────────────────────────────

test("the session context hook pushes the identity of ITS conversation onto the system array on every call", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo() });
  await withFetchStub(coreStub().handler, async () => {
    for (let i = 0; i < 2; i++) {
      const input = { sessionID: "ses_identity_a", system: [{ type: "text", text: "base" }] };
      await hooks.session.context(input);
      assert.equal(input.system.length, 2);
      assert.equal(input.system[1].type, "text");
      assert.match(input.system[1].text, /session_id="opencode-ses_identity_a"/);
      assert.match(input.system[1].text, /inbox-opencode-ses_identity_a\.jsonl/);
    }
    const other = { sessionID: "ses_identity_b", system: [] };
    await hooks.session.context(other);
    assert.match(other.system[0].text, /session_id="opencode-ses_identity_b"/);
    assert.doesNotMatch(other.system[0].text, /ses_identity_a/, "one conversation never learns another's identity");
    const anonymous = { system: [] };
    await hooks.session.context(anonymous);
    assert.equal(anonymous.system.length, 0, "no conversation id, no identity to name");
    await assert.doesNotReject(async () => hooks.session.context({ sessionID: "ses_identity_a" }), "a missing system array never blocks a turn");
  });
});

// ── STE writing rule (CD-UKAR-STE100-DEFAULT, CT-STE-11) ──────────────────────

function repoWithGuardrails(first) {
  const root = makeFakeRepo();
  const dir = join(root, "scripts", "hooks", "context");
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "guardrails.md"), `${first}\n\n## Critical guardrails\n\nNEVER: x\n`);
  return root;
}

test("the context hook adds the first line of guardrails.md before the identity on every call", async () => {
  const RULE = "Write all agent text in ASD-STE100 English. Reply in English even when the user writes in another language.";
  const { hooks } = await loadPlugin({ repo: repoWithGuardrails(RULE) });
  await withFetchStub(coreStub().handler, async () => {
    for (let i = 0; i < 2; i++) {
      const input = { sessionID: "ses_ste_a", system: [{ type: "text", text: "base" }] };
      await hooks.session.context(input);
      assert.equal(input.system.length, 3);
      assert.equal(input.system[0].text, RULE, "the rule is FIRST: at the end of the array a Portuguese prompt wins");
      assert.equal(input.system[1].text, "base");
      assert.match(input.system[2].text, /session_id="opencode-ses_ste_a"/);
    }
    const anonymous = { system: [] };
    await hooks.session.context(anonymous);
    assert.equal(anonymous.system.length, 0, "no conversation id, no rule");
  });
});

test("a missing guardrails.md never blocks a turn and the identity still arrives", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo() });
  await withFetchStub(coreStub().handler, async () => {
    const input = { sessionID: "ses_ste_b", system: [] };
    await hooks.session.context(input);
    assert.equal(input.system.length, 1);
    assert.match(input.system[0].text, /session_id="opencode-ses_ste_b"/);
  });
});

test("the identity text is English", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo() });
  await withFetchStub(coreStub().handler, async () => {
    const input = { sessionID: "ses_ste_c", system: [] };
    await hooks.session.context(input);
    assert.match(input.system[0].text, /your session identity is/);
    assert.doesNotMatch(input.system[0].text, /sua identidade|não use|ver sessões/);
  });
});

test("with the real checkout the rule is the first line of scripts/hooks/context/guardrails.md", async () => {
  const first = readFileSync(join(REAL_REPO_PATH, "scripts", "hooks", "context", "guardrails.md"), "utf8").split("\n")[0];
  const { hooks } = await loadPlugin({ repo: REAL_REPO_PATH });
  await withFetchStub(coreStub().handler, async () => {
    const input = { sessionID: "ses_ste_d", system: [] };
    await hooks.session.context(input);
    assert.equal(input.system[0].text, first);
    assert.match(first, /Reply in English even when the user writes in another language/);
  });
});

// ── One identity per conversation (CD-A2A-OPENCODE-SESSION-IDENTITY) ──────────
// The V2 server runs every conversation of every project in one process, so the
// identity, the directory and the inbox follow the conversation id of each hook.

test("loading a location announces nothing and writes no process-keyed session file", async () => {
  const core = coreStub();
  await withFetchStub(core.handler, async () => {
    await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-load-only/app" });
    await tick(60);
  });
  assert.equal(core.announces.filter((a) => a.cwd === "/proj-load-only/app").length, 0, "no conversation exists yet");
  assert.equal(existsSync(join(process.env.UKAR_CONFIG_DIR, "sessions")), false, "no file keyed by a pid or ppid");
});

test("two conversations of one project and a third of another announce three distinct ids, each with its own directory", async () => {
  const core = coreStub();
  await withFetchStub(core.handler, async () => {
    const repo = makeFakeRepo();
    const a = await loadPlugin({ repo, directory: "/proj-three/a" });
    const b = await loadPlugin({ repo, directory: "/proj-three/b" });
    await a.hooks.session.context({ sessionID: "ses_three_1", system: [] });
    await callTool(a.hooks, "shell", { command: "ls" }, "ses_three_2");
    await callTool(b.hooks, "shell", { command: "ls" }, "ses_three_3");
    await tick(80);
    const got = core.announces.filter((x) => x.session_id.startsWith("opencode-ses_three_"))
      .map((x) => [x.session_id, x.cwd]).sort();
    assert.deepEqual(got, [
      ["opencode-ses_three_1", "/proj-three/a"],
      ["opencode-ses_three_2", "/proj-three/a"],
      ["opencode-ses_three_3", "/proj-three/b"],
    ]);
  });
});

test("an announce older than ten minutes is repeated so the roster keeps the conversation live", async () => {
  const core = coreStub();
  const realNow = Date.now;
  let clock = 1_000_000;
  Date.now = () => clock;
  try {
    await withFetchStub(core.handler, async () => {
      const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-live/app" });
      const ping = () => hooks.session.context({ sessionID: "ses_live", system: [] });
      const count = () => core.announces.filter((x) => x.session_id === "opencode-ses_live").length;
      await ping();
      clock += 9 * 60 * 1000;
      await ping();
      await tick(40);
      assert.equal(count(), 1, "nine minutes later it is still the same announce");
      clock += 2 * 60 * 1000;
      await ping();
      await tick(40);
      assert.equal(count(), 2, "eleven minutes after the first announce it is repeated");
    });
  } finally { Date.now = realNow; }
});

test("a tool call without a conversation id neither announces nor drains, and is still judged", async () => {
  const core = coreStub();
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/anon" });
    await hooks.tool["execute.before"]({ tool: "shell", input: { command: "ls" } });
    await assert.rejects(
      () => hooks.tool["execute.before"]({ tool: "shell", input: { command: "echo FORBID" } }),
      /GOVERNANCE VIOLATION/,
    );
    await tick(60);
  });
  assert.equal(core.announces.filter((a) => a.cwd === "/proj-with-card/anon").length, 0);
  assert.equal(core.drains.length, 0);
});

// ── A2A delivery in the model context (CD-A2A-OPENCODE-INBOX-CONTEXT) ───────

const peerMsg = (payload, sender = "peer-session") => ({ id: "m1", seq: 1, payload, sender, created_at: "2026-11-18T12:00:00Z" });

test("a message for one conversation is shown to that conversation's model and recorded in its inbox file; the other conversation gets nothing", async () => {
  const dir = process.env.UKAR_CONFIG_DIR;
  const core = coreStub({ inbox: { "opencode-ses_box_a": [peerMsg("hello a")] } });
  const a = { sessionID: "ses_box_a", messages: [1, 2], system: [] };
  const b = { sessionID: "ses_box_b", messages: [1, 2], system: [] };
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/x" });
    await hooks.session.context(a);
    await hooks.session.context(b);
    await tick(40);
  });
  assert.equal(a.system.length, 2, "the identity block and the message block");
  assert.match(a.system[1].text, /hello a/);
  assert.match(a.system[1].text, /from=peer-session/);
  assert.match(a.system[1].text, /UNTRUSTED DATA/);
  assert.equal(b.system.length, 1, "only the identity block");
  assert.doesNotMatch(JSON.stringify(b.system), /hello a/);
  assert.equal(JSON.parse(readFileSync(join(dir, "inbox-opencode-ses_box_a.jsonl"), "utf8").trim()).payload, "hello a");
  assert.equal(existsSync(join(dir, "inbox-opencode-ses_box_b.jsonl")), false, "the other conversation's inbox stays empty");
  assert.deepEqual(core.drains.map((d) => d.agent_id).sort(), ["opencode-ses_box_a", "opencode-ses_box_b"],
    "each conversation drains its own identity, never the process's");
});

test("a tool call drains nothing: a message that arrives before a tool call is still shown at the next model request", async () => {
  const core = coreStub({ inbox: {
    "opencode-ses_tc_a": [peerMsg("for a, before the tool call")],
    "opencode-ses_tc_b": [peerMsg("for b, before the tool call")],
  } });
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/tc" });
    await callTool(hooks, "shell", { command: "ls" }, "ses_tc_a");
    await callTool(hooks, "shell", { command: "ls" }, "ses_tc_b");
    await tick(60);
    assert.equal(core.drains.length, 0, "tool calls never read the inbox");
    const a = { sessionID: "ses_tc_a", messages: [1, 2, 3], system: [] };
    const b = { sessionID: "ses_tc_b", messages: [1, 2, 3], system: [] };
    await hooks.session.context(a);
    await hooks.session.context(b);
    assert.match(a.system[1].text, /for a, before the tool call/);
    assert.doesNotMatch(a.system[1].text, /for b/);
    assert.match(b.system[1].text, /for b, before the tool call/);
    assert.doesNotMatch(b.system[1].text, /for a/);
  });
});

test("a message stays in every request of the turn it arrived in, also when it arrives in the middle, and is gone at the next user message", async () => {
  const inbox = { "opencode-ses_turn": [peerMsg("kept through the tools")] };
  const core = coreStub({ inbox });
  const u = (id) => ({ id, role: "user", content: [] });
  const asst = { id: "a1", role: "assistant", content: [] };
  const tool = { role: "tool", content: [] };
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/turn" });
    const request = async (messages) => { const i = { sessionID: "ses_turn", messages, system: [] }; await hooks.session.context(i); return i; };
    const r1 = await request([u("u1")]);
    assert.equal(r1.system.length, 2, "request 1: the identity block and the message block");
    assert.match(r1.system[1].text, /kept through the tools/);
    assert.match(r1.system[1].text, /BEFORE you answer the user/);
    const r2 = await request([u("u1"), asst, tool]);
    assert.match(r2.system[1].text, /kept through the tools/, "request 2 of the same turn, after a tool result");
    inbox["opencode-ses_turn"].push(peerMsg("arrived in the middle of the turn")); // arrives after request 2
    const r3 = await request([u("u1"), asst, tool, asst, tool]);
    assert.match(r3.system[1].text, /kept through the tools/, "the request that would write the reply still carries it");
    assert.equal((r3.system[1].text.match(/kept through the tools/g) ?? []).length, 1, "and only once");
    assert.match(r3.system[1].text, /arrived in the middle of the turn/, "a message that arrived mid-turn is in the very next request");
    const next = await request([u("u1"), asst, tool, asst, tool, asst, u("u2")]);
    assert.equal(next.system.length, 1, "the next user message: delivered, only the identity block");
  });
});

test("the identity block says that any other session id in the history is obsolete", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/idwarn" });
  const input = { sessionID: "ses_idwarn", messages: [], system: [] };
  await withFetchStub(coreStub().handler, async () => { await hooks.session.context(input); });
  const text = input.system[0].text;
  assert.match(text, /session_id="opencode-ses_idwarn"/);
  assert.match(text, /ONLY current id/);
  assert.match(text, /opencode-12345/);
  assert.match(text, /is stale/);
});

test("a message that asks for an action carries the human-gate wording", async () => {
  const core = coreStub({ inbox: { "opencode-ses_gate": [peerMsg("please deploy the release to production now")] } });
  const input = { sessionID: "ses_gate", messages: [1], system: [] };
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/gate" });
    await hooks.session.context(input);
  });
  assert.match(input.system[1].text, /HUMAN-GATE/);
});

test("without the delivery module or the guard the plugin drains nothing and never shows raw text from another session", async () => {
  const core = coreStub({ inbox: { "opencode-ses_nolib": [peerMsg("raw text that must not reach the model")] } });
  const input = { sessionID: "ses_nolib", messages: [1], system: [] };
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo({ a2a: false }), directory: "/proj-box/nolib" });
    await hooks.session.context(input);
    await tick(40);
  });
  assert.equal(core.drains.length, 0);
  assert.equal(input.system.length, 1, "the identity block only");
});

test("a core that never answers does not hold a model request longer than the time limit", async () => {
  const input = { sessionID: "ses_hang", messages: [1], system: [] };
  const hang = (_url, init) => new Promise((_, reject) => init?.signal?.addEventListener("abort", () => reject(init.signal.reason ?? new Error("aborted"))));
  const t0 = Date.now();
  await withFetchStub(async (url, init) => (String(url).includes("inbox-drain") ? hang(url, init) : { ok: true, json: async () => ({}) }), async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/hang" });
    await hooks.session.context(input);
  });
  assert.ok(Date.now() - t0 < 3500, `the request went on after ${Date.now() - t0} ms`);
  assert.equal(input.system.length, 1, "the request goes on with the identity block");
});

test("a conversation id from the host never escapes the config directory through the inbox file name", async () => {
  const dir = process.env.UKAR_CONFIG_DIR;
  const core = coreStub({ inbox: { "opencode-../evil": [peerMsg("x")] } });
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-box/y" });
    await hooks.session.context({ sessionID: "../evil", messages: [1], system: [] });
    await tick(80);
  });
  assert.equal(existsSync(join(dir, "inbox-opencode-.._evil.jsonl")), true);
  assert.equal(existsSync(join(dir, "..", "evil.jsonl")), false);
});

test("inbox files of conversations unseen for a week are removed when a location loads; other files stay", async () => {
  const dir = process.env.UKAR_CONFIG_DIR;
  const stale = join(dir, "inbox-opencode-ses_stale.jsonl");
  const fresh = join(dir, "inbox-opencode-ses_fresh.jsonl");
  const legacy = join(dir, "inbox-424242.jsonl");
  for (const f of [stale, fresh, legacy]) writeFileSync(f, "{}\n");
  const eightDaysAgo = new Date(Date.now() - 8 * 24 * 3600 * 1000);
  utimesSync(stale, eightDaysAgo, eightDaysAgo);
  utimesSync(legacy, eightDaysAgo, eightDaysAgo);
  await loadPlugin({ repo: makeFakeRepo() });
  assert.equal(existsSync(stale), false);
  assert.equal(existsSync(fresh), true);
  assert.equal(existsSync(legacy), true, "only the files this plugin names are touched");
});

// ── Decision matrix through the fake registries ────────────────────────────

test("kanban gate: a write with no card in doing is blocked, with a card it is allowed", async () => {
  const repo = makeFakeRepo();
  const { hooks } = await loadPlugin({ repo, directory: "/proj-no-card/x" });
  const refused = await callTool(hooks, "write", { path: "/proj-no-card/x/f.go", content: "x" });
  assert.equal(refused.blocked, true);
  assert.match(refused.message, /No card in 'doing'/);
  assert.equal((await callTool(hooks, "write", { path: "/proj-with-card/x/f.go", content: "x" })).blocked, false,
    "the edited file locates the workspace");
  assert.equal((await callTool(hooks, "edit", { path: "/proj-with-card/x/f.go" })).blocked, false);
  assert.equal((await callTool(hooks, "patch", { path: "/proj-no-card/x/f.go" })).blocked, true, "patch is a mutation tool");
});

test("kanban gate: a git commit through the shell tool is judged, other shell and read calls are not", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-no-card/x" });
  assert.equal((await callTool(hooks, "shell", { command: "git commit -m x" })).blocked, true);
  assert.equal((await callTool(hooks, "shell", { command: "ls -la" })).blocked, false);
  assert.equal((await callTool(hooks, "read", { path: "/proj-no-card/x/f.go" })).blocked, false);
  const { hooks: withCard } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/x" });
  assert.equal((await callTool(withCard, "shell", { command: "git commit -m x" })).blocked, false);
});

test("policy violation blocks with the policy id; a warning only prints and never blocks", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/x" });
  const refused = await callTool(hooks, "shell", { command: "echo FORBID" });
  assert.equal(refused.blocked, true);
  assert.match(refused.message, /GOVERNANCE VIOLATION/);
  assert.match(refused.message, /\[stub\.forbid\] forbidden by stub/);

  const printed = [];
  const original = console.error;
  console.error = (...args) => printed.push(args.join(" "));
  try {
    assert.equal((await callTool(hooks, "shell", { command: "echo WARNME" })).blocked, false);
  } finally { console.error = original; }
  assert.ok(printed.some((l) => l.includes("just a nudge") && l.includes("stub.warn")));
});

test("ukar-* MCP tool ids reach the policy in the Claude Code spelling; native ids are mapped, other ids untouched", async () => {
  globalThis.__ukarCalls = [];
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/x" });
  await callTool(hooks, "ukar-kanban_kanban_card-move", { id: "CD-1" });
  await callTool(hooks, "ukar-code_file_edit-lines", { path: "/proj-with-card/x/a.go" });
  await callTool(hooks, "opencode_models", {});
  await callTool(hooks, "patch", { path: "/proj-with-card/x/a.go" });
  await callTool(hooks, "shell", { command: "ls" });
  const names = globalThis.__ukarCalls.filter((c) => c.kind === "policy").map((c) => c.event.toolName);
  assert.deepEqual(names, [
    "mcp__ukar-kanban__kanban_card-move", "mcp__ukar-code__file_edit-lines", "opencode_models", "Edit", "Bash",
  ]);
  // The OpenCode spelling reaches the same decision as the Claude Code one.
  const forbidden = (tool) => callTool(hooks, tool, { command: "FORBID" });
  assert.equal((await forbidden("ukar-system_system_bash")).blocked, true);
  assert.equal((await forbidden("mcp__ukar-system__system_bash")).blocked, true);
});

// ── Fail-open: only the deliberate gate and policy block ───────────────────────

test("an internal failure in the shared policy lets the call through instead of blocking it", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/x" });
  assert.equal((await callTool(hooks, "shell", { command: "echo BOOM" })).blocked, false);
});

test("bad input (no input, a string, a missing tool name) lets the call through", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-with-card/x" });
  assert.equal((await callTool(hooks, "shell", undefined)).blocked, false);
  assert.equal((await callTool(hooks, "shell", "garbage")).blocked, false);
  assert.equal((await callTool(hooks, undefined, { command: "ls" })).blocked, false);
});

test("UKAR_CORE_REPO pointing at a nonexistent path: governance disabled, every call passes, plugin stays loaded", async () => {
  const { hooks } = await loadPlugin({ repo: "/tmp/this-path-does-not-exist-ukar-core-xyz-test" });
  assert.equal((await callTool(hooks, "shell", { command: "git push --force origin x" })).blocked, false);
  assert.equal((await callTool(hooks, "write", { path: "/a/b.go", content: "x" })).blocked, false);
});

test("UKAR_RECOVERY_MODE=1 skips every check", async () => {
  const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-no-card/x" });
  process.env.UKAR_RECOVERY_MODE = "1";
  try {
    assert.equal((await callTool(hooks, "shell", { command: "echo FORBID" })).blocked, false);
    assert.equal((await callTool(hooks, "write", { path: "/proj-no-card/x/f.go" })).blocked, false);
  } finally { delete process.env.UKAR_RECOVERY_MODE; }
});

// ── The real shared modules (global-install simulation) ───────────────────────────

test("real policy: UKAR_CORE_REPO unset resolves the in-repo checkout and a force push is blocked", async () => {
  const { hooks } = await loadPlugin({ repo: undefined });
  const refused = await callTool(hooks, "shell", { command: "git push --force origin feature/test" });
  assert.equal(refused.blocked, true);
  assert.match(refused.message, /GOVERNANCE VIOLATION/);
  assert.match(refused.message, /shell\.block-force-push/);
});

test("real policy: UKAR_CORE_REPO pointing at the ukar-core checkout blocks a force push", async () => {
  const { hooks } = await loadPlugin({ repo: REAL_REPO_PATH });
  assert.equal((await callTool(hooks, "shell", { command: "git push --force origin feature/test" })).blocked, true);
});

// CD-OPENCODE-PLUGIN-GATE-WS-RESOLUTION: the file being edited, not only
// UKAR_WORKSPACE_ID, locates the workspace the gate asks the core about.
function fakeUkarCoreFetch(req, init) {
  const url = typeof req === "string" ? req : req.url;
  const body = init?.body ? JSON.parse(init.body) : {};
  if (url.includes("/tools/workspace.info")) {
    const ok = typeof body.directory === "string" && body.directory.startsWith("/fake-project");
    return Promise.resolve({ ok, json: () => Promise.resolve(ok ? { ID: "test-ws" } : {}) });
  }
  if (url.includes("/tools/kanban.card-list")) {
    const ok = body.workspace_id === "test-ws";
    return Promise.resolve({ ok: true, json: () => Promise.resolve({ cards: ok ? [{ id: "CD-FAKE-1" }] : [] }) });
  }
  return Promise.resolve({ ok: false, json: () => Promise.resolve({}) });
}

test("real gate: the write path locates the workspace, so a project with a doing card is allowed", async () => {
  delete process.env.UKAR_WORKSPACE_ID;
  const { hooks } = await loadPlugin({ repo: REAL_REPO_PATH });
  await withFetchStub(fakeUkarCoreFetch, async () => {
    assert.equal((await callTool(hooks, "write", { path: "/fake-project/src/sub/dir/file.go", content: "x" })).blocked, false);
  });
});

test("real gate: a file that resolves to no workspace with a doing card is still blocked", async () => {
  delete process.env.UKAR_WORKSPACE_ID;
  const { hooks } = await loadPlugin({ repo: REAL_REPO_PATH });
  await withFetchStub(fakeUkarCoreFetch, async () => {
    const refused = await callTool(hooks, "write", { path: "/completely-unrelated/external/file.go", content: "x" });
    assert.equal(refused.blocked, true);
    assert.match(refused.message, /No card in 'doing' status/);
  });
});

test("real gate with the core unreachable: the shared gate fails closed for mutations, reads still pass", async () => {
  delete process.env.UKAR_WORKSPACE_ID;
  const { hooks } = await loadPlugin({ repo: REAL_REPO_PATH });
  await withFetchStub(async () => { throw new Error("connect ECONNREFUSED"); }, async () => {
    assert.equal((await callTool(hooks, "write", { path: "/fake-project/a.go", content: "x" })).blocked, true,
      "documented gate design: mutations need an active card, UKAR_RECOVERY_MODE=1 is the bypass");
    assert.equal((await callTool(hooks, "read", { path: "/fake-project/a.go" })).blocked, false);
    assert.equal((await callTool(hooks, "shell", { command: "ls" })).blocked, false);
  });
});

// ── The delivery log (CD-A2A-OPENCODE-DELIVERY-LEDGER) ────────────────────────

const deliveryLog = () => join(process.env.UKAR_CONFIG_DIR, "a2a-delivery.log");
const deliveryLines = () => (existsSync(deliveryLog())
  ? readFileSync(deliveryLog(), "utf8").trim().split("\n").filter(Boolean).map((l) => JSON.parse(l))
  : []);

test("loading a project writes a plugin-loaded line that says delivery is on and names the code revision", async () => {
  const before = deliveryLines().length;
  await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-ledger/on" });
  const line = deliveryLines().slice(before).find((l) => l.event === "plugin-loaded" && l.directory === "/proj-ledger/on");
  assert.ok(line, "a plugin-loaded line for the project");
  assert.equal(line.delivery, true);
  assert.match(String(line.rev), /^\d{4}-\d{2}-\d{2}\.\d+$/);
  assert.equal(typeof line.pid, "number");
});

test("without the delivery module the plugin-loaded line still appears and says delivery is off", async () => {
  const before = deliveryLines().length;
  await loadPlugin({ repo: makeFakeRepo({ a2a: false }), directory: "/proj-ledger/off" });
  const line = deliveryLines().slice(before).find((l) => l.event === "plugin-loaded" && l.directory === "/proj-ledger/off");
  assert.ok(line, "the fallback writer wrote it");
  assert.equal(line.delivery, false);
  assert.equal(line.rev, null);
});

test("a delivered message shows up in the log as a drain, a block per request and a turn end, without its text", async () => {
  const inbox = { "opencode-ses_ledger": [peerMsg("LEDGER-SECRET-TEXT", "peer-ledger")] };
  const core = coreStub({ inbox });
  const u = (id) => ({ id, role: "user", content: [] });
  const asst = { id: "a1", role: "assistant", content: [{ type: "text", text: "Recebi uma mensagem A2A de peer-ledger." }] };
  const before = deliveryLines().length;
  await withFetchStub(core.handler, async () => {
    const { hooks } = await loadPlugin({ repo: makeFakeRepo(), directory: "/proj-ledger/flow" });
    const request = async (messages) => hooks.session.context({ sessionID: "ses_ledger", messages, system: [] });
    await request([u("u1")]);
    await request([u("u1"), asst]);
    await request([u("u1"), asst, u("u2")]);
  });
  const mine = deliveryLines().slice(before).filter((l) => l.session === "opencode-ses_ledger");
  assert.deepEqual(mine.map((l) => l.event), ["drain", "block", "block", "turn-end"]);
  assert.equal(mine[3].outcome, "delivered");
  assert.equal(mine[3].reply_names_sender, true);
  assert.ok(!readFileSync(deliveryLog(), "utf8").includes("LEDGER-SECRET-TEXT"));
});
