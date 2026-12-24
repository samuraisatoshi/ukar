// scripts/hooks/a2a-client.test.js — node-native tests for the A2A client
// transport/identity helpers (CD-1279). Run: `node scripts/hooks/a2a-client.test.js`.
const assert = require("node:assert");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const client = require("./a2a-client.js");

let n = 0;
function test(name, fn) {
  fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

// withSocket runs fn with a stand-in socket path that exists on disk.
function withSocket(fn) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "sock"));
  const sock = path.join(dir, "ukar.sock");
  fs.writeFileSync(sock, "");
  try {
    fn(sock);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

// buildCurlArgs: forced TCP path uses the loopback base and no --unix-socket.
test("buildCurlArgs targets TCP loopback when forced", () => {
  const args = client.buildCurlArgs("agent.roster-announce", { forceTCP: true });
  assert.ok(args.includes(`${client.TCP_BASE}/tools/agent.roster-announce`), "TCP url");
  assert.ok(!args.includes("--unix-socket"), "no unix-socket in TCP mode");
});

// buildCurlArgs: an explicit existing socket → UDS url + --unix-socket.
test("buildCurlArgs prefers the UDS when the socket exists", () => {
  withSocket((sock) => {
    const args = client.buildCurlArgs("agent.credential-bootstrap", { socket: sock, platform: "darwin" });
    assert.ok(args.includes("--unix-socket"), "must use --unix-socket");
    assert.ok(args.includes(sock), "must reference the socket path");
    assert.ok(args.includes("http://localhost/tools/agent.credential-bootstrap"), "UDS url");
  });
});

// CD-A2A-WINDOWS-TRANSPORT: Windows has no peercred anchor, so never the UDS.
test("buildCurlArgs uses TCP on win32 even when the socket exists", () => {
  withSocket((sock) => {
    assert.strictEqual(client.socketAvailable(sock, "win32"), false, "socketAvailable is false on win32");
    const args = client.buildCurlArgs("agent.roster-announce", { socket: sock, platform: "win32" });
    assert.ok(!args.includes("--unix-socket"), "no unix-socket on win32");
    assert.ok(args.includes(`${client.TCP_BASE}/tools/agent.roster-announce`), "TCP url on win32");
  });
});

test("buildCurlArgs honors base, maxTime and the workspace header", () => {
  const args = client.buildCurlArgs("workspace.info", { forceTCP: true, base: "http://127.0.0.1:7000/", maxTime: 3, workspace: "WS1" });
  assert.ok(args.includes("http://127.0.0.1:7000/tools/workspace.info"), "base without double slash");
  assert.strictEqual(args[args.indexOf("--max-time") + 1], "3", "max time");
  assert.ok(args.includes("X-Ukar-Workspace: WS1"), "workspace header");
});

// The body never goes in the argv: it goes on stdin, so no quoting applies.
test("buildCurlArgs reads the body from stdin", () => {
  const args = client.buildCurlArgs("agent.send", { forceTCP: true });
  assert.deepStrictEqual(args.slice(-3), ["--data-binary", "@-", `${client.TCP_BASE}/tools/agent.send`]);
  assert.ok(!args.includes("-d"), "no -d argument");
});

// buildCurlArgs: the identity secret is injected as a header when present.
test("buildCurlArgs injects X-Ukar-Identity-Secret when a secret is given", () => {
  const args = client.buildCurlArgs("agent.send", { forceTCP: true, secret: "s3cr3t" });
  assert.ok(args.includes("X-Ukar-Identity-Secret: s3cr3t"), "secret header present");
});

test("buildCurlArgs omits the identity header when no secret", () => {
  const args = client.buildCurlArgs("agent.send", { forceTCP: true });
  assert.ok(!args.join(" ").includes("X-Ukar-Identity-Secret"), "no secret header");
});

// postTool runs the program with an argv array (no shell) and the JSON body on
// stdin, unchanged — a single quote in the body survives.
test("postTool runs curl with argv and the body on stdin", () => {
  let seen = null;
  const exec = (file, argv, options) => {
    seen = { file, argv, options };
    return '{"ok":true}';
  };
  const body = { note: "it's a test", n: 1 };
  const out = client.postTool("agent.send", body, { forceTCP: true, exec });
  assert.deepStrictEqual(out, { ok: true }, "parsed answer");
  assert.strictEqual(seen.file, "curl", "program is curl");
  assert.ok(Array.isArray(seen.argv) && !seen.argv.includes("curl"), "argv excludes the program");
  assert.strictEqual(seen.options.input, JSON.stringify(body), "body on stdin, unchanged");
  assert.strictEqual(seen.options.shell, undefined, "no shell option");
});

test("postTool returns null on failure and {} on an empty answer", () => {
  const fail = () => { throw new Error("curl: (7) Failed to connect"); };
  assert.strictEqual(client.postTool("agent.send", {}, { forceTCP: true, exec: fail }), null);
  assert.deepStrictEqual(client.postTool("agent.send", {}, { forceTCP: true, exec: () => "" }), {});
});

// Static guard: no hook may build a curl command string for a shell. On Windows
// the shell is cmd.exe, which breaks POSIX quoting (CD-A2A-WINDOWS-TRANSPORT).
test("no hook builds a curl command string", () => {
  const dir = __dirname;
  const offenders = [];
  for (const name of fs.readdirSync(dir)) {
    if (!/\.(c|m)?js$/.test(name) || /\.test\.|-test\./.test(name)) continue;
    const src = fs.readFileSync(path.join(dir, name), "utf8");
    if (/[`'"]curl\s/.test(src)) offenders.push(name);
  }
  assert.deepStrictEqual(offenders, [], `hooks with a curl command string: ${offenders.join(", ")}`);
});

test("a2a-client never uses execSync", () => {
  const src = fs.readFileSync(path.join(__dirname, "a2a-client.js"), "utf8");
  assert.ok(!/\bexecSync\b/.test(src), "a2a-client.js must not use execSync");
});

// identity cache round-trips 0600.
test("writeIdentity/readIdentity round-trip with 0600 perms", () => {
  const sid = "test-session-" + n;
  const rec = { workspace_id: "BACK-END", alias: "go-workers", secret: "abc", rotates_at: "" };
  assert.ok(client.writeIdentity(sid, rec), "write must succeed");
  const back = client.readIdentity(sid);
  assert.deepStrictEqual(back, rec, "read must return the written record");
  const mode = fs.statSync(client.identityPath(sid)).mode & 0o777;
  assert.strictEqual(mode, 0o600, `identity file must be 0600, got ${mode.toString(8)}`);
  fs.rmSync(client.identityPath(sid), { force: true });
});

test("readIdentity returns null when absent", () => {
  assert.strictEqual(client.readIdentity("nonexistent-session-xyz"), null);
});

process.stdout.write(`\n${n} tests passed\n`);
