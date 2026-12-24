"use strict";
// EP-071 W2 demo (CD-677): runs INSIDE the Podman sandbox via ukar-exec-sandbox.sh.
// Proves (1) it can reach ukar-core and compose a tool call, and (2) isolation:
// cannot write the (read-only) rootfs and the host repo is not visible. Emits only
// a compact summary. Uses require("ukar-exec") resolved via NODE_PATH=/app.
const fs = require("fs");
const { tool } = require("ukar-exec");

(async () => {
  const ws = await tool("workspace.info", { id: process.env.UKAR_WORKSPACE_ID });

  let canWriteRootFs = false;
  try { fs.writeFileSync("/ukar-escape-test", "x"); canWriteRootFs = true; } catch (_) {}
  let hostRepoVisible = false;
  try { hostRepoVisible = fs.existsSync("/Users/alice/Documents/DevLabs"); } catch (_) {}

  const summary = {
    coreReachable: !!(ws && (ws.ID || ws.id)),
    workspace: (ws && (ws.ID || ws.id)) || null,
    canWriteRootFs,    // expect false (--read-only)
    hostRepoVisible,   // expect false (host FS not mounted)
  };
  process.stdout.write(JSON.stringify(summary) + "\n");
})().catch((e) => {
  process.stderr.write(String(e && e.message ? e.message : e) + "\n");
  process.exit(1);
});

