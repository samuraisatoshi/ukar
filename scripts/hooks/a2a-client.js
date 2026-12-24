// scripts/hooks/a2a-client.js — A2A client transport + identity credential
// (EP-123 W5-client, CD-1279). The only way a hook reaches ukar-core.
//
// (1) It prefers the authenticated Unix domain socket (~/.ukar/ukar-core.sock,
// CD-1277), with a loopback-TCP fallback. On win32 it always uses TCP: Windows
// has no peercred anchor (peercred/cred_other.go), so the socket adds nothing.
// (2) It runs curl with execFileSync and an argv array, never through a shell,
// and sends the body on stdin. cmd.exe does not remove POSIX single quotes, so
// a shell command string broke every call on Windows (CD-A2A-WINDOWS-TRANSPORT).
// (3) It bootstraps the durable identity credential (CD-1272) over the UDS and
// attaches the X-Ukar-Identity-Secret header. Tests: a2a-client.test.js.
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const TCP_BASE = "http://127.0.0.1:6583";

// udsPath returns the configured/default UDS path, matching cmd/ukar-core/uds.go.
function udsPath() {
  const env = (process.env.UKAR_UDS_PATH || "").trim();
  if (env) return env;
  return path.join(os.homedir(), ".ukar", "ukar-core.sock");
}

// socketAvailable reports whether the UDS can be used: never on win32, else
// when the socket path exists (a stale path just falls back to TCP).
function socketAvailable(sock, platform = process.platform) {
  if (platform === "win32") return false;
  try {
    return fs.existsSync(sock || udsPath());
  } catch {
    return false;
  }
}

// buildCurlArgs returns the curl argv for a tool POST. The body is not in the
// argv: postTool writes it to stdin (--data-binary @-), so no quoting applies
// and a large body stays under the Windows command-line limit. Options: forceTCP,
// socket, platform, base (TCP base URL), secret, workspace, connectTimeout and
// maxTime (seconds).
function buildCurlArgs(tool, opts = {}) {
  const useUDS = opts.forceTCP ? false : socketAvailable(opts.socket, opts.platform);
  const base = String(opts.base || TCP_BASE).replace(/\/+$/, "");
  const url = useUDS ? `http://localhost/tools/${tool}` : `${base}/tools/${tool}`;
  const args = [
    "curl",
    "--connect-timeout", String(opts.connectTimeout || 2),
    "--max-time", String(opts.maxTime || 8),
    "-sf", "-X", "POST",
  ];
  if (useUDS) args.push("--unix-socket", opts.socket || udsPath());
  args.push("-H", "Content-Type: application/json");
  if (opts.secret) args.push("-H", `X-Ukar-Identity-Secret: ${opts.secret}`);
  if (opts.workspace) args.push("-H", `X-Ukar-Workspace: ${opts.workspace}`);
  args.push("--data-binary", "@-", url);
  return args;
}

// postTool runs a tool POST and returns the parsed JSON, {} for an empty body,
// or null on any failure (callers are fail-open). opts.exec replaces
// execFileSync in tests.
function postTool(tool, body, opts = {}) {
  const args = buildCurlArgs(tool, opts);
  const run = opts.exec || execFileSync;
  try {
    const out = run(args[0], args.slice(1), {
      input: JSON.stringify(body === undefined ? {} : body),
      stdio: ["pipe", "pipe", "pipe"],
      encoding: "utf8",
      timeout: ((opts.maxTime || 8) + 1) * 1000,
      windowsHide: true,
    });
    return out ? JSON.parse(out) : {};
  } catch {
    return null;
  }
}

// identityPath is the 0600 cache file for a session's durable credential.
function identityPath(sessionID) {
  return path.join(os.homedir(), ".config", "ukar", "identity", `${sessionID}.json`);
}

// readIdentity returns the cached {workspace_id, alias, secret, rotates_at} for a
// session, or null when absent/unreadable.
function readIdentity(sessionID) {
  try {
    return JSON.parse(fs.readFileSync(identityPath(sessionID), "utf8"));
  } catch {
    return null;
  }
}

// writeIdentity persists the credential cache 0600 (dir 0700).
function writeIdentity(sessionID, rec) {
  try {
    const p = identityPath(sessionID);
    fs.mkdirSync(path.dirname(p), { recursive: true, mode: 0o700 });
    fs.writeFileSync(p, JSON.stringify(rec), { mode: 0o600 });
    return true;
  } catch {
    return false;
  }
}

// bootstrapIdentity mints/rotates the credential for (workspaceID, alias) over
// the authenticated UDS and caches it. Returns the record or null. No-op returns
// null when the UDS is unavailable (bootstrap requires the peercred anchor — a
// loopback-TCP bootstrap would be refused 403 by design).
function bootstrapIdentity(sessionID, workspaceID, alias) {
  if (!socketAvailable() || !workspaceID || !alias) return null;
  const resp = postTool("agent.credential-bootstrap", { workspace_id: workspaceID, alias });
  if (!resp || !resp.secret) return null;
  const rec = { workspace_id: workspaceID, alias, secret: resp.secret, rotates_at: resp.rotates_at || "" };
  writeIdentity(sessionID, rec);
  return rec;
}

module.exports = {
  udsPath,
  socketAvailable,
  buildCurlArgs,
  postTool,
  identityPath,
  readIdentity,
  writeIdentity,
  bootstrapIdentity,
  TCP_BASE,
};
