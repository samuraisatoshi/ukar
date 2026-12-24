// scripts/hooks/kanban-gate-check.test.js — node-native regression test for
// CD-GATE-HOOK-FILEPATH-RESOLUTION: the hook must derive workspace from
// tool_input.file_path, not solely from the hook PROCESS's own cwd — a
// client (e.g. OpenCode) can spawn the hook from a directory unrelated to
// the file actually being edited, and never sends workspace_roots.
// Run: `node scripts/hooks/kanban-gate-check.test.js` (exit 0 = pass).
import assert from "node:assert";
import { spawn } from "node:child_process";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const HOOK_PATH = path.join(__dirname, "kanban-gate-check.js");

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

// Fakes ukar-core's two endpoints the hook calls: workspace.info (resolves a
// directory to a workspace id) and kanban.card-list (doing-card lookup).
// Only "/fake-project" (and anything under it) resolves to "test-ws", which
// has one doing card — everything else resolves to no workspace / no card.
function startFakeUkarCore() {
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        const parsed = body ? JSON.parse(body) : {};
        res.setHeader("Content-Type", "application/json");
        if (req.url === "/tools/workspace.info") {
          if (typeof parsed.directory === "string" && parsed.directory.startsWith("/fake-project")) {
            res.end(JSON.stringify({ ID: "test-ws" }));
          } else {
            res.statusCode = 404;
            res.end(JSON.stringify({ error: "not found" }));
          }
          return;
        }
        if (req.url === "/tools/kanban.card-list") {
          if (parsed.workspace_id === "test-ws") {
            res.end(JSON.stringify({ cards: [{ id: "CD-FAKE-1" }] }));
          } else {
            res.end(JSON.stringify({ cards: [] }));
          }
          return;
        }
        res.statusCode = 404;
        res.end("{}");
      });
    });
    server.listen(0, "127.0.0.1", () => resolve(server));
  });
}

function runHook(stdinPayload, { cwd, ukarPort }) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [HOOK_PATH], {
      cwd,
      env: { ...process.env, UKAR_ADDR: `x:${ukarPort}`, UKAR_RECOVERY_MODE: "" },
      stdio: ["pipe", "pipe", "pipe"],
    });
    let stderr = "";
    child.stderr.on("data", (c) => (stderr += c));
    child.on("error", reject);
    child.on("close", (code) => resolve({ code, stderr }));
    child.stdin.write(JSON.stringify(stdinPayload));
    child.stdin.end();
  });
}

(async () => {
  const server = await startFakeUkarCore();
  const ukarPort = server.address().port;
  // Hook is spawned from an unrelated directory (simulates a client, e.g.
  // OpenCode, whose hook subprocess does not run from the project's cwd).
  const unrelatedCwd = "/tmp";

  try {
    await test("file_path under the real project resolves and allows, even though the hook's own cwd is unrelated", async () => {
      const { code, stderr } = await runHook(
        { tool_name: "Write", tool_input: { file_path: "/fake-project/src/sub/dir/file.go" } },
        { cwd: unrelatedCwd, ukarPort },
      );
      assert.strictEqual(code, 0, `expected exit 0, got ${code}; stderr: ${stderr}`);
    });

    await test("file_path outside any registered workspace still gets the no-doing-card rejection", async () => {
      const { code, stderr } = await runHook(
        { tool_name: "Write", tool_input: { file_path: "/completely-unrelated/external/file.go" } },
        { cwd: unrelatedCwd, ukarPort },
      );
      assert.strictEqual(code, 2, `expected exit 2 (blocked), got ${code}`);
      assert.ok(stderr.includes("No card in 'doing' status"), `expected rejection message, got: ${stderr}`);
    });

    await test("file_path outside every workspace is judged by the session folder's workspace (CD-WORKSPACE-GLOBAL-PIN)", async () => {
      const { code, stderr } = await runHook(
        { tool_name: "Write", tool_input: { file_path: "/home-dir/.claude/memory/note.md" }, workspace_roots: ["/fake-project"] },
        { cwd: unrelatedCwd, ukarPort },
      );
      assert.strictEqual(code, 0, `expected exit 0 (session folder has a doing card), got ${code}; stderr: ${stderr}`);
    });

    await test("file_path and session folder both outside every workspace still get the refusal (fail closed)", async () => {
      const { code, stderr } = await runHook(
        { tool_name: "Write", tool_input: { file_path: "/home-dir/.claude/memory/note.md" }, workspace_roots: ["/other-unregistered"] },
        { cwd: unrelatedCwd, ukarPort },
      );
      assert.strictEqual(code, 2, `expected exit 2 (blocked), got ${code}`);
      assert.ok(stderr.includes("No card in 'doing' status"), `expected rejection message, got: ${stderr}`);
    });

    await test("non-mutation tool (no file_path) is a no-op, independent of cwd", async () => {
      const { code } = await runHook({ tool_name: "Read", tool_input: { file_path: "/fake-project/src/file.go" } }, { cwd: unrelatedCwd, ukarPort });
      assert.strictEqual(code, 0);
    });

    console.log(`\n${n} passing`);
  } finally {
    server.close();
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
