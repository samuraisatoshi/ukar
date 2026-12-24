#!/usr/bin/env node
// scripts/cleanup-stale-sessions.js — CD-922 TTL fallback cleanup.
// Removes ~/.config/ukar/sessions/{PID} files for sessions whose parent process
// is no longer running. Safe to run manually or via cron. Fail-open: never throws.
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const sessionsDir = path.join(os.homedir(), ".config", "ukar", "sessions");

function isProcessAlive(pid) {
  try {
    process.kill(pid, 0);
    return true;
  } catch (e) {
    return e.code === "EPERM"; // process exists but we lack permission
  }
}

let entries;
try {
  entries = fs.readdirSync(sessionsDir);
} catch {
  process.exit(0); // directory doesn't exist — nothing to clean
}

let removed = 0;
let kept = 0;

for (const name of entries) {
  const pid = parseInt(name, 10);
  if (isNaN(pid)) continue; // skip non-numeric entries

  const filePath = path.join(sessionsDir, name);
  if (isProcessAlive(pid)) {
    kept++;
    continue;
  }

  try {
    fs.rmSync(filePath, { force: true });
    removed++;
    if (process.stdout.isTTY) {
      process.stdout.write(`removed stale session file: ${filePath}\n`);
    }
  } catch {
    /* non-fatal */
  }
}

if (process.stdout.isTTY) {
  process.stdout.write(`cleanup-stale-sessions: removed=${removed} kept=${kept}\n`);
}
process.exit(0);
