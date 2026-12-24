/**
 * Tests for scripts/lib/ukar-policy.js (CD-GUARDRAIL-BASH-FILE-MUTATION-GAP).
 *
 * The real kanban.require-active-cardtask / logViolationToKB logic talks to
 * ukar-core over HTTP via execFileSync("curl", ...) — synchronous, since this
 * is a PreToolUse hook. Rather than depending on the live, shared ukar-core
 * and its real card/cardtask state (flaky, and risks cross-contaminating
 * other sessions' workspaces), this file runs a tiny stub HTTP server that
 * answers the exact endpoints the policy engine calls, with fixtures set per
 * test.
 *
 * The stub MUST run in a worker thread, not the main thread: execFileSync
 * blocks the caller's event loop for the duration of the curl subprocess
 * call, so an in-process (main-thread) HTTP server would deadlock — the
 * server can't process the very request curl is synchronously waiting on.
 * A worker_thread has its own independent event loop and keeps responding
 * while the main thread is blocked.
 *
 * UKAR_ADDR is set BEFORE the dynamic import of ukar-policy.js, since UKAR_BASE
 * is a module-load-time constant derived from it.
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import { Worker } from "node:worker_threads";
import { homedir } from "node:os";
import path from "node:path";

const PORT = 18173;
process.env.UKAR_ADDR = `127.0.0.1:${PORT}`;
process.env.UKAR_WORKSPACE_ID = "GUARDRAIL-TEST-WS";

const STUB_SOURCE = `
const { createServer } = require("node:http");
const { parentPort } = require("node:worker_threads");

let fixtures = { doingCards: [], cardtasks: [], kbAddShouldFail: false, kbAddCalls: 0 };

parentPort.on("message", (msg) => {
  if (msg.type === "setFixtures") {
    fixtures = { kbAddCalls: 0, ...msg.fixtures };
    parentPort.postMessage({ type: "ack" });
  } else if (msg.type === "getKbAddCalls") {
    parentPort.postMessage({ type: "kbAddCalls", value: fixtures.kbAddCalls });
  }
});

const server = createServer((req, res) => {
  let body = "";
  req.on("data", (c) => { body += c; });
  req.on("end", () => {
    res.setHeader("Content-Type", "application/json");
    if (req.url === "/tools/workspace.info") {
      res.end(JSON.stringify({ ID: "GUARDRAIL-TEST-WS" }));
    } else if (req.url === "/tools/kanban.card-list") {
      res.end(JSON.stringify({ cards: fixtures.doingCards }));
    } else if (req.url === "/tools/cardtask.list") {
      res.end(JSON.stringify(fixtures.cardtasks));
    } else if (req.url === "/tools/workspace.kb-add") {
      fixtures.kbAddCalls += 1;
      if (fixtures.kbAddShouldFail) {
        res.statusCode = 500;
        res.end("{}");
      } else {
        res.end(JSON.stringify({ id: "fake-kb-id", status: "draft" }));
      }
    } else {
      res.statusCode = 404;
      res.end("{}");
    }
  });
});

server.listen(${PORT}, "127.0.0.1", () => parentPort.postMessage({ type: "ready" }));
`;

let worker;
let findShellCodeFileWrite;
let evaluatePolicy;
let evaluateWarnings;

function workerRequest(msg, expectType) {
  return new Promise((resolve) => {
    const onMessage = (reply) => {
      if (reply.type === expectType) {
        worker.off("message", onMessage);
        resolve(reply);
      }
    };
    worker.on("message", onMessage);
    worker.postMessage(msg);
  });
}

async function setFixtures(fixtures) {
  await workerRequest({ type: "setFixtures", fixtures }, "ack");
}

async function getKbAddCalls() {
  const reply = await workerRequest({ type: "getKbAddCalls" }, "kbAddCalls");
  return reply.value;
}

test.before(async () => {
  worker = new Worker(STUB_SOURCE, { eval: true });
  await new Promise((resolve) => {
    worker.once("message", (msg) => { if (msg.type === "ready") resolve(); });
  });
  ({ findShellCodeFileWrite, evaluatePolicy, evaluateWarnings } = await import("./ukar-policy.js"));
});

test.after(async () => {
  await worker.terminate();
});

const CODE_RE = /\.(?:go|ts|tsx|js|mjs|cjs|py|cs|java|kt|rs|rb|php|swift)$/i;

// ── findShellCodeFileWrite (pure, no network) ───────────────────────────────

test("findShellCodeFileWrite: detects the reported real case (python3 heredoc, var assigned then open(var,'w'))", () => {
  const cmd = `python3 - <<'EOF'
p='Tests/WTMShellTests/Web/ContainerBridgeTests.swift'
s=open(p).read()
open(p,'w').write(s)
EOF`;
  assert.equal(findShellCodeFileWrite(cmd, CODE_RE), "Tests/WTMShellTests/Web/ContainerBridgeTests.swift");
});

test("findShellCodeFileWrite: detects python3 literal open('path','w')", () => {
  assert.equal(
    findShellCodeFileWrite(`python3 -c "open('internal/domain/filemanager/create.go','w').write('x')"`, CODE_RE),
    "internal/domain/filemanager/create.go",
  );
});

test("findShellCodeFileWrite: detects sed -i (BSD form, two quoted args before the path)", () => {
  assert.equal(
    findShellCodeFileWrite(`sed -i '' 's/foo/bar/' internal/domain/pathsafe/confine.go`, CODE_RE),
    "internal/domain/pathsafe/confine.go",
  );
});

test("findShellCodeFileWrite: detects sed -i (GNU form, one quoted arg before the path)", () => {
  assert.equal(
    findShellCodeFileWrite(`sed -i 's/foo/bar/' internal/domain/pathsafe/confine.go`, CODE_RE),
    "internal/domain/pathsafe/confine.go",
  );
});

test("findShellCodeFileWrite: detects tee", () => {
  assert.equal(
    findShellCodeFileWrite(`echo "package main" | tee internal/domain/pathsafe/newfile.go`, CODE_RE),
    "internal/domain/pathsafe/newfile.go",
  );
});

test("findShellCodeFileWrite: detects shell redirection >", () => {
  assert.equal(
    findShellCodeFileWrite(`printf 'package main\\n' > internal/domain/pathsafe/newfile.go`, CODE_RE),
    "internal/domain/pathsafe/newfile.go",
  );
});

test("findShellCodeFileWrite: false-positive guard — mentioning a filename without writing it", () => {
  assert.equal(
    findShellCodeFileWrite(`echo "see internal/domain/pathsafe/confine.go for details"`, CODE_RE),
    null,
  );
});

test("findShellCodeFileWrite: false-positive guard — '>' inside a quoted commit message", () => {
  assert.equal(
    findShellCodeFileWrite(`git commit -m "fix: update create.go behavior > done"`, CODE_RE),
    null,
  );
});

test("findShellCodeFileWrite: false-positive guard — plain read command (git log)", () => {
  assert.equal(
    findShellCodeFileWrite(`git log --oneline -- internal/domain/filemanager/create.go | head -5`, CODE_RE),
    null,
  );
});

// ── kanban.require-active-cardtask over Bash (via the worker stub) ─────────

const REAL_CASE_CMD = `python3 - <<'EOF'
p='Tests/WTMShellTests/Web/ContainerBridgeTests.swift'
s=open(p).read()
open(p,'w').write(s)
EOF`;

test("kanban.require-active-cardtask: blocks the reported real case when no cardtask is in doing", async () => {
  await setFixtures({ doingCards: [], cardtasks: [] });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: REAL_CASE_CMD },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "kanban.require-active-cardtask");
  assert.ok(hit, "expected kanban.require-active-cardtask to fire");
  // CD-TOOLNAME-HOST-FORMATS: the tool to call is named in both host spellings.
  assert.match(hit.message, /mcp__ukar-kanban__cardtask_decompose \(OpenCode: ukar-kanban_cardtask_decompose\) card_id=/);
  assert.match(hit.message, /mcp__ukar-kanban__cardtask_move \(OpenCode: ukar-kanban_cardtask_move\) id=/);
});

test("kanban.require-active-cardtask: allows the same command when a cardtask is in doing", async () => {
  await setFixtures({
    doingCards: [{ id: "CD-TEST" }],
    cardtasks: [{ id: "CD-TEST-T01", status: "doing" }],
  });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: REAL_CASE_CMD },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "kanban.require-active-cardtask");
  assert.equal(hit, undefined, "did not expect kanban.require-active-cardtask to fire");
});

test("kanban.require-active-cardtask: does not fire for a Bash command that only mentions a filename", async () => {
  await setFixtures({ doingCards: [] }); // would block if detection (buggily) fired
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: `echo "see internal/domain/pathsafe/confine.go for details"` },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "kanban.require-active-cardtask");
  assert.equal(hit, undefined);
});

// ── logViolationToKB best-effort behavior ──────────────────────────────────

test("evaluatePolicy: a failing workspace.kb-add call never throws and the real violation is still returned", async () => {
  await setFixtures({ kbAddShouldFail: true });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: "git push --force origin feature/test" },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "shell.block-force-push");
  assert.ok(hit, "the real violation must still be returned even though KB logging failed");
  assert.ok((await getKbAddCalls()) > 0, "expected workspace.kb-add to have been attempted");
});

// ── security.block-shell-sensitive-file: heredoc-body vs command-position ──
// (CD-GUARDRAIL-NATIVE-TOOL-REDIRECT) — the real case this session hit on
// PR #3505's own commit: a commit message built via `$(cat <<'EOF' ... EOF)`
// merely MENTIONED ".npmrc" in prose inside the heredoc body, and the old
// token-based check (evaluated on the raw command) treated that prose
// mention as if it were a path being read, blocking a legitimate commit.

const NPMRC_WORD = ".npmrc";
const ID_RSA_WORD = ".ssh/id_rsa";

test("security.block-shell-sensitive-file: a commit message heredoc merely mentioning a sensitive filename is allowed", async () => {
  await setFixtures({ doingCards: [] });
  const command =
    `git commit -m "$(cat <<'EOF'\n` +
    `feat(npm): fix registry\n\n` +
    `packaging/npm/${NPMRC_WORD} pointed at a feed that does not exist.\n` +
    `EOF\n)"`;
  const violations = evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command }, cwd: process.cwd() });
  const hit = violations.find((v) => v.id === "security.block-shell-sensitive-file");
  assert.equal(hit, undefined, "a heredoc-body mention must not be treated as a file read");
});

test("security.block-shell-sensitive-file: cat on a quoted real sensitive path still blocks", async () => {
  await setFixtures({ doingCards: [] });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: `cat "/Users/x/${ID_RSA_WORD}"` },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "security.block-shell-sensitive-file");
  assert.ok(hit, "a real cat on a sensitive file must still be blocked");
});

test("security.block-shell-sensitive-file: cat on an unquoted sensitive path still blocks", async () => {
  await setFixtures({ doingCards: [] });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: `cat ~/${NPMRC_WORD}` },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "security.block-shell-sensitive-file");
  assert.ok(hit, "a real cat on a sensitive file must still be blocked");
});

test("security.block-shell-sensitive-file: a commit with no cat invocation at all is allowed", async () => {
  await setFixtures({ doingCards: [] });
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: "git commit -F /tmp/msg.txt" },
    cwd: process.cwd(),
  });
  const hit = violations.find((v) => v.id === "security.block-shell-sensitive-file");
  assert.equal(hit, undefined);
});

// ── file.block-md-direct-read / file.block-bash-read: path scoping ────────
// (CD-GUARDRAIL-NATIVE-TOOL-REDIRECT) — the real case this session hit
// repeatedly: a .md file OUTSIDE the managed repo entirely (this session's
// own Claude Code memory under ~/.claude/projects/.../memory/) was blocked
// by extension alone, with no MCP UKAR equivalent to redirect to.

const repoRoot = process.cwd();
const externalMemoryMd = path.join(homedir(), ".claude/projects/-example/memory/feedback-example.md");
const inRepoMd = path.join(repoRoot, "obsidian-vault/12-Scope-Docs/example.md");

test("file.block-md-direct-read: a .md outside the managed repo is allowed", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Read", args: { file_path: externalMemoryMd }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-md-direct-read");
  assert.equal(hit, undefined, "a .md outside the repo has no MCP UKAR equivalent to redirect to");
});

test("file.block-md-direct-read: a .md inside the managed repo still blocks", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Read", args: { file_path: inRepoMd }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-md-direct-read");
  assert.ok(hit, "a .md inside the repo must still redirect to vault_read-section");
});

test("file.block-bash-read: cat on a .md outside the managed repo (tilde path) is allowed", () => {
  const violations = evaluatePolicy({
    client: "claude-code",
    toolName: "Bash",
    args: { command: "cat ~/.claude/projects/-example/memory/feedback-example.md" },
    cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-bash-read");
  assert.equal(hit, undefined);
});

test("file.block-bash-read: cat on a .md inside the managed repo still blocks", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash", args: { command: "cat docs/Install.md" }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-bash-read");
  assert.ok(hit);
});

// ── file.block-ukar-log-read / file.block-bash-read: UKAR's own temp logs ───
// (CD-GUARDRAIL-UKAR-LOG-READ-REDIRECT) — the real case this session hit
// repeatedly: /tmp/ukar-pty-<id>-<ts>.log (workspace_pty_runner.go:88) read via
// native Read/cat dozens of times instead of file_read-section, now that
// CD-WORKSPACE-EXTERNAL-PATH-REGISTRY makes file_read-section able to reach
// it once registered. Deliberately NOT gated on isInsideManagedRepo — these
// logs always live outside the repo (/tmp), by design.

test("file.block-ukar-log-read: an UKAR-generated log (ukar-pty-*.log) is blocked", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Read",
    args: { file_path: "/tmp/ukar-pty-default-1793397768012.log" }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-ukar-log-read");
  assert.ok(hit, "an ukar-*.log must redirect to file_read-section even though it's outside the repo");
});

test("file.block-ukar-log-read: a third-party .log without the ukar- prefix is allowed", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Read",
    args: { file_path: "/var/log/system.log" }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-ukar-log-read");
  assert.equal(hit, undefined, "a non-UKAR .log has no MCP UKAR equivalent to redirect to");
});

test("file.block-bash-read: cat on an UKAR-generated log is blocked", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: "cat /tmp/ukar-analyze-8824d309.log" }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-bash-read");
  assert.ok(hit);
});

test("file.block-bash-read: cat on a third-party .log is allowed", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: "cat /var/log/system.log" }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "file.block-bash-read");
  assert.equal(hit, undefined);
});

// ── CD-GOV-POLICY-UKAR-RUN-LOGS: runbook run logs under ~/.ukar/runbook-runs ──
// The real case: a native Read of a runbook step log passed because the log
// policy only matched ukar-*.log basenames, and step logs are named step-N.log.

const RUN_STEP_LOG =
  "/Users/alice/.ukar/runbook-runs/rc-0-5-4-clean-room-verification-20261106-1794001985014972000/step-3.log";
const RUN_REDIRECT_NAMES = ["runbook_runs", "workspace_external-path-add", "file_read"];

function evalRead(file_path) {
  return evaluatePolicy({ client: "claude-code", toolName: "Read", args: { file_path }, cwd: repoRoot });
}

function evalBash(command) {
  return evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command }, cwd: repoRoot });
}

test("file.block-ukar-log-read: a native Read of a runbook step log is blocked and names the UKAR tools", () => {
  const hit = evalRead(RUN_STEP_LOG).find((v) => v.id === "file.block-ukar-log-read");
  assert.ok(hit, "the exact Read that slipped through must be redirected");
  for (const name of RUN_REDIRECT_NAMES) {
    assert.ok(hit.message.includes(name), `the redirect must name ${name}`);
  }
});

test("file.block-ukar-log-read: any file of a run directory is blocked, a sibling UKAR directory is not", () => {
  const record = evalRead("/Users/alice/.ukar/runbook-runs/run-1/summary.json");
  assert.ok(record.find((v) => v.id === "file.block-ukar-log-read"));
  const sibling = evalRead("/Users/alice/.ukar/release-candidates/v0.5.4-rc1/SHA256SUMS");
  assert.equal(sibling.find((v) => v.id === "file.block-ukar-log-read"), undefined);
});

test("file.block-bash-read: cat, head, tail, less and grep on a runbook run log are blocked", () => {
  const commands = [
    `cat ${RUN_STEP_LOG}`,
    `tail -n 40 ${RUN_STEP_LOG}`,
    "head -20 ~/.ukar/runbook-runs/run-1/step-0.log",
    "less ~/.ukar/runbook-runs/run-1/step-1.log",
    "grep -n ERROR ~/.ukar/runbook-runs/run-1/step-2.log",
    "cd /tmp && cat /Users/alice/.ukar/runbook-runs/run-1/step-4.log",
  ];
  for (const command of commands) {
    const hit = evalBash(command).find((v) => v.id === "file.block-bash-read");
    assert.ok(hit, `must be blocked: ${command}`);
    for (const name of RUN_REDIRECT_NAMES) {
      assert.ok(hit.message.includes(name), `the redirect for "${command}" must name ${name}`);
    }
  }
});

test("run-log policy: prose that quotes a run log path and unrelated reads are allowed", () => {
  const allowed = [
    'git commit -m "docs: never cat /Users/alice/.ukar/runbook-runs/run-1/step-0.log, use runbook_runs"',
    "cat /var/log/system.log",
    "ls ~/.ukar/runbook-runs/",
  ];
  for (const command of allowed) {
    const hit = evalBash(command).find((v) => v.id === "file.block-bash-read");
    assert.equal(hit, undefined, `must stay allowed: ${command}`);
  }
  assert.equal(evalRead("/var/log/system.log").find((v) => v.id === "file.block-ukar-log-read"), undefined);
});

// ── exec.block-shell-code-file-write + detector for typed config (.tf etc.) ──
// (CD-GUARDRAIL-SHELL-CODE-WRITE-BLOCK) — the reported real case: an agent edits
// main.tf via `python3 open(p,'w')` heredoc, bypassing the terraform_* tools.

const TF_RE = /\.(?:tf|ya?ml|toml|json)$/i;

test("findShellCodeFileWrite: detects python heredoc writing main.tf (typed-config RE)", () => {
  const cmd = `python3 - <<'EOF'
p='infra/main.tf'
s=open(p).read()
open(p,'w').write(s)
EOF`;
  assert.equal(findShellCodeFileWrite(cmd, TF_RE), "infra/main.tf");
});

test("findShellCodeFileWrite: detects perl -i in-place edit of a typed-config file", () => {
  assert.equal(
    findShellCodeFileWrite(`perl -i -pe 's/a/b/' infra/main.tf`, TF_RE),
    "infra/main.tf",
  );
});

test("exec.block-shell-code-file-write: python write to an in-repo main.tf is blocked and routed to terraform_*", () => {
  const abs = path.join(repoRoot, "infra/main.tf");
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: `python3 -c "open('${abs}','w').write('x')"` }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "exec.block-shell-code-file-write");
  assert.ok(hit, "a python write to an in-repo .tf must be blocked");
  assert.match(hit.message, /terraform_/, "the .tf redirect must name terraform_*");
});

test("exec.block-shell-code-file-write: python write to an in-repo .yaml routes to data-yaml-set", () => {
  const abs = path.join(repoRoot, "config/app.yaml");
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: `python3 -c "open('${abs}','w').write('x')"` }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "exec.block-shell-code-file-write");
  assert.ok(hit);
  assert.match(hit.message, /data-yaml-set/);
});

test("exec.block-shell-code-file-write: a write OUTSIDE the repo (/tmp) is allowed", () => {
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: `python3 -c "open('/tmp/x.tf','w').write('x')"` }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "exec.block-shell-code-file-write");
  assert.equal(hit, undefined, "codegen/scratch outside the repo must not be blocked");
});

test("exec.block-shell-code-file-write: a read-only command is allowed", () => {
  const abs = path.join(repoRoot, "infra/main.tf");
  const violations = evaluatePolicy({
    client: "claude-code", toolName: "Bash",
    args: { command: `python3 -c "print(open('${abs}').read())"` }, cwd: repoRoot,
  });
  const hit = violations.find((v) => v.id === "exec.block-shell-code-file-write");
  assert.equal(hit, undefined, "reading (open without 'w'/'a') must not be blocked");
});

// ── exec.warn-inline-program-use-runbook (Caso 2: ops → runbook) ────────────

test("evaluateWarnings: a substantial inline ops heredoc warns about runbooks", () => {
  const cmd = `adb disconnect >/dev/null 2>&1; python3 -I - <<'EOF'
import asyncio
HOST='198.51.100.72'
async def probe(p):
    try:
        r,w = await asyncio.wait_for(asyncio.open_connection(HOST,p),0.8)
        w.close()
    except Exception: pass
asyncio.run(probe(5555))
EOF`;
  const warns = evaluateWarnings({ client: "claude-code", toolName: "Bash", args: { command: cmd }, cwd: repoRoot });
  const hit = warns.find((w) => w.id === "exec.warn-inline-program-use-runbook");
  assert.ok(hit, "a multi-line interpreter ops heredoc should nudge toward a runbook");
  assert.match(hit.message, /runbook/);
});

test("evaluateWarnings: a trivial one-liner does not warn about runbooks", () => {
  const warns = evaluateWarnings({ client: "claude-code", toolName: "Bash", args: { command: `python3 -c "print(1)"` }, cwd: repoRoot });
  const hit = warns.find((w) => w.id === "exec.warn-inline-program-use-runbook");
  assert.equal(hit, undefined, "a trivial one-liner must not trigger the runbook nudge");
});

// ── shell.block-ungated-release-push (CD-RELGOV-04) ─────────────────────────

test("shell.block-ungated-release-push: blocks direct git push and gh pr/release when policy exists", () => {
  for (const command of [
    "git push origin main",
    "git -C . push origin main",
    "git push --dry-run && git push origin main",
    "echo --dry-run && git push origin main",
    "gh pr create --title test",
    "gh pr merge 12",
    "gh release create v1.6.0",
  ]) {
    const violations = evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command }, cwd: repoRoot });
    const hit = violations.find((v) => v.id === "shell.block-ungated-release-push");
    assert.ok(hit, `expected block for ${command}`);
  }
});

test("shell.block-ungated-release-push: allows dry-run, prose echo, and repos without release policy", () => {
  const dry = evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command: "git push --dry-run origin main" }, cwd: repoRoot });
  assert.equal(dry.find((v) => v.id === "shell.block-ungated-release-push"), undefined);
  const prose = evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command: 'echo "git push origin main"' }, cwd: repoRoot });
  assert.equal(prose.find((v) => v.id === "shell.block-ungated-release-push"), undefined);
  const noPolicy = evaluatePolicy({ client: "claude-code", toolName: "Bash", args: { command: "git push origin main" }, cwd: "/tmp" });
  assert.equal(noPolicy.find((v) => v.id === "shell.block-ungated-release-push"), undefined);
});
