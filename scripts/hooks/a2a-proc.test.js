// scripts/hooks/a2a-proc.test.js — node-native tests for the cross-platform
// process helpers (CD-A2A-WINDOWS-TRANSPORT). Run: `node scripts/hooks/a2a-proc.test.js`.
const assert = require("node:assert");
const { spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const proc = require("./a2a-proc.js");

let n = 0;
async function test(name, fn) {
  await fn();
  n++;
  process.stdout.write(`ok - ${name}\n`);
}

function tmpHome() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "a2a-proc-"));
}

(async () => {
  await test("sleepMs waits without a child process", () => {
    const t0 = Date.now();
    proc.sleepMs(120);
    assert.ok(Date.now() - t0 >= 100, "waited about 120 ms");
  });

  await test("pidFile keeps the session id safe as a file name", () => {
    const p = proc.pidFile("../../etc/x y", "/home/u");
    assert.strictEqual(path.dirname(p), path.join("/home/u", ".ukar", "sessions"));
    assert.ok(!path.basename(p).includes("/") && !path.basename(p).includes(" "), path.basename(p));
  });

  await test("recordSubscriber and readPid round-trip", () => {
    const home = tmpHome();
    assert.ok(proc.recordSubscriber("s1", 4242, home));
    assert.strictEqual(proc.readPid("s1", home), 4242);
    assert.strictEqual(proc.readPid("absent", home), 0);
    fs.rmSync(home, { recursive: true, force: true });
  });

  await test("subscriberRunning is true for a live recorded PID, without pgrep", () => {
    const home = tmpHome();
    proc.recordSubscriber("s2", process.pid, home);
    const pgrep = () => { throw new Error("pgrep must not run"); };
    assert.strictEqual(proc.subscriberRunning("s2", { home, platform: "linux", pgrep }), true);
    fs.rmSync(home, { recursive: true, force: true });
  });

  await test("subscriberRunning never calls pgrep on win32", () => {
    const home = tmpHome();
    let called = false;
    const pgrep = () => { called = true; return true; };
    assert.strictEqual(proc.subscriberRunning("s3", { home, platform: "win32", pgrep }), false);
    assert.strictEqual(called, false, "pgrep is POSIX only");
    fs.rmSync(home, { recursive: true, force: true });
  });

  await test("subscriberRunning falls back to pgrep on POSIX", () => {
    const home = tmpHome();
    let pattern = "";
    const pgrep = (p) => { pattern = p; return true; };
    assert.strictEqual(proc.subscriberRunning("s4", { home, platform: "darwin", pgrep }), true);
    assert.strictEqual(pattern, "a2a-subscribe.js s4");
    fs.rmSync(home, { recursive: true, force: true });
  });

  await test("stopSubscriber ends the recorded process and never calls pkill on win32", async () => {
    const home = tmpHome();
    const child = spawn(process.execPath, ["-e", "setTimeout(()=>{}, 30000)"], { stdio: "ignore" });
    const exited = new Promise((resolve) => child.on("exit", resolve));
    proc.recordSubscriber("s5", child.pid, home);
    let pkillCalled = false;
    proc.stopSubscriber("s5", { home, platform: "win32", pkill: () => { pkillCalled = true; } });
    await exited;
    assert.strictEqual(pkillCalled, false, "pkill is POSIX only");
    assert.ok(!fs.existsSync(proc.pidFile("s5", home)), "PID file removed");
    fs.rmSync(home, { recursive: true, force: true });
  });

  await test("stopSubscriber uses pkill as the POSIX fallback", () => {
    const home = tmpHome();
    let pattern = "";
    proc.stopSubscriber("s6", { home, platform: "linux", pkill: (p) => { pattern = p; } });
    assert.strictEqual(pattern, "a2a-subscribe.js s6");
    fs.rmSync(home, { recursive: true, force: true });
  });

  // Static guard: the session hooks call no POSIX-only program directly.
  await test("a2a-session and a2a-stop call no POSIX-only program directly", () => {
    for (const name of ["a2a-session.js", "a2a-stop.js"]) {
      const src = fs.readFileSync(path.join(__dirname, name), "utf8");
      assert.ok(!/\bexecSync\b/.test(src), `${name} uses execSync`);
      for (const prog of ["sleep", "pgrep", "pkill"]) {
        assert.ok(!new RegExp(`[\`'"]${prog}[\\s\`'"]`).test(src), `${name} calls ${prog}`);
      }
    }
  });

  process.stdout.write(`\n${n} tests passed\n`);
})().catch((err) => {
  process.stderr.write(`FAIL: ${err.stack || err}\n`);
  process.exit(1);
});

