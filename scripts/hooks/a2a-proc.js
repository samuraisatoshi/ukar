// scripts/hooks/a2a-proc.js — process helpers for the A2A hooks that work on
// macOS, Linux and Windows (CD-A2A-WINDOWS-TRANSPORT). The hooks used sleep,
// pgrep and pkill, which Windows does not have. Here the wait is Atomics.wait,
// and the subscribe daemon is tracked by a PID file per session. On POSIX,
// pgrep and pkill stay as a fallback for a daemon started before the PID file
// existed. Tests: a2a-proc.test.js.
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

// sleepMs blocks this process for ms milliseconds with no child process.
function sleepMs(ms) {
  const n = Math.max(0, Math.floor(Number(ms) || 0));
  if (n > 0) Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, n);
}

// safeID keeps a session id usable as a file name (session ids are UUIDs).
function safeID(sessionID) {
  return String(sessionID || "").replace(/[^A-Za-z0-9._-]/g, "_");
}

// pidFile is the file that holds the PID of a session's subscribe daemon.
function pidFile(sessionID, home = os.homedir()) {
  return path.join(home, ".ukar", "sessions", `subscribe-${safeID(sessionID)}.pid`);
}

// alive reports whether a process with this PID exists.
function alive(pid) {
  if (!Number.isInteger(pid) || pid <= 0) return false;
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    return err && err.code === "EPERM"; // exists, owned by another user
  }
}

// readPid returns the PID in the session's PID file, or 0.
function readPid(sessionID, home) {
  try {
    return Number.parseInt(fs.readFileSync(pidFile(sessionID, home), "utf8").trim(), 10) || 0;
  } catch {
    return 0;
  }
}

// recordSubscriber writes the daemon PID for the session. False on failure.
function recordSubscriber(sessionID, pid, home) {
  try {
    const p = pidFile(sessionID, home);
    fs.mkdirSync(path.dirname(p), { recursive: true, mode: 0o700 });
    fs.writeFileSync(p, String(pid), { mode: 0o600 });
    return true;
  } catch {
    return false;
  }
}

// pgrepMatches runs pgrep with an argv array (POSIX only). True on a match.
function pgrepMatches(pattern) {
  try {
    execFileSync("pgrep", ["-f", pattern], { stdio: "pipe", timeout: 1500 });
    return true;
  } catch {
    return false; // pgrep exits non-zero when nothing matches
  }
}

// subscriberRunning reports whether the session's daemon runs. opts: platform,
// home, pgrep (replaces pgrepMatches in tests).
function subscriberRunning(sessionID, opts = {}) {
  if (alive(readPid(sessionID, opts.home))) return true;
  if ((opts.platform || process.platform) === "win32") return false;
  return (opts.pgrep || pgrepMatches)(`a2a-subscribe.js ${sessionID}`);
}

// stopSubscriber ends the session's daemon and removes its PID file. opts:
// platform, home, kill (replaces process.kill), pkill (replaces the POSIX pkill).
function stopSubscriber(sessionID, opts = {}) {
  const kill = opts.kill || ((pid) => process.kill(pid));
  const pid = readPid(sessionID, opts.home);
  if (alive(pid)) {
    try { kill(pid); } catch { /* already gone */ }
  }
  try { fs.rmSync(pidFile(sessionID, opts.home), { force: true }); } catch { /* ignore */ }
  if ((opts.platform || process.platform) === "win32") return;
  const pkill = opts.pkill || ((pattern) => execFileSync("pkill", ["-f", pattern], { stdio: "ignore", timeout: 3000 }));
  try { pkill(`a2a-subscribe.js ${sessionID}`); } catch { /* no daemon — fine */ }
}

module.exports = { sleepMs, pidFile, alive, readPid, recordSubscriber, subscriberRunning, stopSubscriber };

