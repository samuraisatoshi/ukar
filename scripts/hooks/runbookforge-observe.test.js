// scripts/hooks/runbookforge-observe.test.js — node-native test for
// CD-RUNBOOKFORGE-NATIVE-BASH-CAPTURE: the PostToolUse hook forwards a
// substantial native-Bash command to /tools/runbookforge.observe, skips trivial
// or failed or non-Bash calls, and is strictly fail-open (never non-zero exit).
// Run: `node scripts/hooks/runbookforge-observe.test.js` (exit 0 = pass).
import assert from "node:assert";
import { spawn } from "node:child_process";
import http from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const HOOK_PATH = path.join(__dirname, "runbookforge-observe.js");

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

// Fake ukar-core that records POSTs to /tools/runbookforge.observe.
function startFakeUkarCore(received) {
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        if (req.url === "/tools/runbookforge.observe") {
          received.push(body ? JSON.parse(body) : {});
          res.setHeader("Content-Type", "application/json");
          res.end(JSON.stringify({ accepted: true }));
          return;
        }
        res.statusCode = 404;
        res.end("{}");
      });
    });
    server.listen(0, "127.0.0.1", () => resolve(server));
  });
}

function runHook(stdinPayload, ukarURL) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [HOOK_PATH], {
      env: { ...process.env, UKAR_URL: ukarURL },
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

const HEREDOC = "python3 - <<'EOF'\nimport socket\nfor p in range(1024):\n    socket.socket().connect_ex(('h', p))\nEOF";

(async () => {
  const received = [];
  const server = await startFakeUkarCore(received);
  const port = server.address().port;
  const ukarURL = `http://127.0.0.1:${port}`;

  try {
    await test("forwards a substantial native Bash op with command + cwd", async () => {
      received.length = 0;
      const { code } = await runHook(
        { tool_name: "Bash", tool_input: { command: HEREDOC }, workspace_roots: ["/fake-project"] },
        ukarURL,
      );
      assert.strictEqual(code, 0, `expected exit 0, got ${code}`);
      assert.strictEqual(received.length, 1, `expected 1 forward, got ${received.length}`);
      assert.strictEqual(received[0].command, HEREDOC);
      assert.strictEqual(received[0].cwd, "/fake-project");
    });

    await test("skips a trivial command (noise pre-filter)", async () => {
      received.length = 0;
      const { code } = await runHook(
        { tool_name: "Bash", tool_input: { command: "ls -la" }, workspace_roots: ["/fake-project"] },
        ukarURL,
      );
      assert.strictEqual(code, 0);
      assert.strictEqual(received.length, 0, "trivial command must not be forwarded");
    });

    await test("skips a failed Bash call", async () => {
      received.length = 0;
      const { code } = await runHook(
        { tool_name: "Bash", tool_input: { command: HEREDOC }, tool_response: { is_error: true } },
        ukarURL,
      );
      assert.strictEqual(code, 0);
      assert.strictEqual(received.length, 0, "failed command must not be forwarded");
    });

    await test("ignores non-Bash tools", async () => {
      received.length = 0;
      const { code } = await runHook(
        { tool_name: "Write", tool_input: { file_path: "/x", content: "y" } },
        ukarURL,
      );
      assert.strictEqual(code, 0);
      assert.strictEqual(received.length, 0);
    });

    await test("fail-open when ukar-core is unreachable", async () => {
      received.length = 0;
      const { code } = await runHook(
        { tool_name: "Bash", tool_input: { command: HEREDOC }, workspace_roots: ["/fake-project"] },
        "http://127.0.0.1:1", // nothing listening
      );
      assert.strictEqual(code, 0, "hook must exit 0 even when the endpoint is down");
    });
  } finally {
    server.close();
  }
  process.stdout.write(`\n${n} passed\n`);
})();
