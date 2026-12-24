// scripts/hooks/a2a-clone-alias.js — stable "<workspace-id>-clone-N" alias
// allocation for parallel sessions in the same workspace (CD-A2A-TERMINAL-CLONE-ALIAS).
//
// Only the FIRST session in a workspace gets the plain default alias for free
// (session_roster.go AnnounceWithFallback). Every other parallel session in the
// SAME workspace needs an explicit agent.iam call to become addressable by name.
// This module computes that alias deterministically per PHYSICAL TERMINAL, so a
// restart of the same terminal recovers the same clone number instead of racing
// for the next free one — the registry is the source of stability, not the OS pty
// number itself (which macOS/Linux may eventually reuse for an unrelated shell).
//
// Pure/testable: all filesystem paths are parameters with safe defaults, no
// module-load side effects. Callers (a2a-session.js) are fail-open — any error
// here should be caught by the caller and treated as "no clone alias this time".
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

// defaultRegistryPath is the durable per-machine map of
// {workspace_id: {terminal_key: N}}. Overridable (tests, UKAR_CLONE_REGISTRY_PATH).
function defaultRegistryPath() {
  return (
    process.env.UKAR_CLONE_REGISTRY_PATH ||
    path.join(os.homedir(), ".ukar", "sessions", "clone-registry.json")
  );
}

// terminalKey returns a best-effort stable identifier for the CALLING terminal:
// the tty of the parent process (the shell/terminal emulator, not this hook's own
// piped stdin), e.g. "ttys003". Falls back to "ppid:<n>" when no tty is resolvable
// (detached process, CI, non-interactive shell) — still stable across restarts of
// that exact parent process, just not across a full terminal-tab close/reopen.
// Windows has no ps and no tty name, so it uses the ppid key directly.
function terminalKey(platform = process.platform) {
  if (platform !== "win32") {
    try {
      const tty = execFileSync("ps", ["-o", "tty=", "-p", String(process.ppid)], {
        stdio: "pipe",
        encoding: "utf8",
        timeout: 1500,
      }).trim();
      if (tty && tty !== "??" && tty !== "?") return `tty:${tty}`;
    } catch {
      /* ps unavailable or ppid gone — fall through */
    }
  }
  return `ppid:${process.ppid}`;
}

// readRegistry returns the parsed registry, or {} when absent/corrupt (fail-open).
function readRegistry(registryPath) {
  try {
    return JSON.parse(fs.readFileSync(registryPath, "utf8"));
  } catch {
    return {};
  }
}

// writeRegistry persists the registry. Returns false (never throws) on failure.
function writeRegistry(registryPath, reg) {
  try {
    fs.mkdirSync(path.dirname(registryPath), { recursive: true });
    fs.writeFileSync(registryPath, JSON.stringify(reg), "utf8");
    return true;
  } catch {
    return false;
  }
}

// smallestFreeIndex returns the smallest integer >= 2 not already present in
// `used` (a Set of numbers). Clone numbering starts at 2 — the primary session's
// plain alias (no suffix) is the implicit "1".
function smallestFreeIndex(used) {
  let n = 2;
  while (used.has(n)) n++;
  return n;
}

// allocateCloneIndex returns the stable clone index for (workspaceID, terminalKey)
// within the given registry, allocating and persisting a new one (the smallest
// free N) the first time this exact terminal is seen for this workspace.
function allocateCloneIndex(workspaceID, tkey, registryPath = defaultRegistryPath()) {
  const reg = readRegistry(registryPath);
  const forWorkspace = reg[workspaceID] || {};
  if (typeof forWorkspace[tkey] === "number") {
    return forWorkspace[tkey];
  }
  const used = new Set(Object.values(forWorkspace).filter((v) => typeof v === "number"));
  const n = smallestFreeIndex(used);
  forWorkspace[tkey] = n;
  reg[workspaceID] = forWorkspace;
  writeRegistry(registryPath, reg);
  return n;
}

// cloneAlias returns the full "<workspace-id>-clone-<N>" alias for this terminal.
function cloneAlias(workspaceID, tkey, registryPath = defaultRegistryPath()) {
  return `${workspaceID}-clone-${allocateCloneIndex(workspaceID, tkey, registryPath)}`;
}

module.exports = {
  defaultRegistryPath,
  terminalKey,
  readRegistry,
  writeRegistry,
  smallestFreeIndex,
  allocateCloneIndex,
  cloneAlias,
};
