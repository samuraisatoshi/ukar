/**
 * Shared fail-open reporter for blocked governance and gate violations.
 * Posts to ukar-core POST /tools/episodic.governance-violation with a short
 * timeout so blocking hooks never hang or alter their exit code / refusal text.
 */

import http from "node:http";
import { resolveWorkspaceSync } from "./ukar-workspace-resolver.js";

function corePort() {
  const raw = process.env.UKAR_CORE_URL || "";
  if (raw) {
    try {
      const u = new URL(raw);
      return Number(u.port || (u.protocol === "https:" ? 443 : 80));
    } catch { /* fall through */ }
  }
  const addr = process.env.UKAR_ADDR || "";
  const part = addr.split(":")[1];
  const parsed = Number(part);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 6583;
}

/**
 * Fires a best-effort POST with <= 500ms timeout. Never throws or blocks.
 */
export function reportGovernanceViolation({
  workspaceId = "",
  sessionId = "",
  cardId = "",
  policyId = "",
  gateType = "",
  toolName = "",
  summary = "",
  detail = "",
  cwd = process.cwd(),
  port = corePort(),
  timeoutMs = 450,
} = {}) {
  try {
    const ws = workspaceId || resolveWorkspaceSync(cwd) || "";
    const text = String(summary || detail || "").trim();
    if (!ws || !text) return;

    const body = JSON.stringify({
      workspace_id: ws,
      session_id: String(sessionId || ""),
      card_id: String(cardId || ""),
      policy_id: String(policyId || gateType || "policy"),
      gate_type: String(gateType || "guardrails"),
      tool_name: String(toolName || ""),
      summary: text.slice(0, 240),
      detail: String(detail || text).slice(0, 360),
    });

    const req = http.request({
      host: "127.0.0.1",
      port,
      path: "/tools/episodic.governance-violation",
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Content-Length": Buffer.byteLength(body),
      },
      timeout: timeoutMs,
    });
    req.on("error", () => {});
    req.on("timeout", () => req.destroy());
    req.write(body);
    req.end();
    // Unref so the hook exits cleanly without waiting on an unreachable server.
    if (typeof req.socket?.unref === "function") req.socket.unref();
  } catch {
    /* strictly fail-open */
  }
}

/**
 * Awaits the POST (max timeoutMs) for short-lived CLI hooks that call process.exit(2).
 */
export function reportGovernanceViolationSync(opts = {}) {
  return new Promise((resolve) => {
    try {
      const ws = opts.workspaceId || resolveWorkspaceSync(opts.cwd || process.cwd()) || "";
      const text = String(opts.summary || opts.detail || "").trim();
      if (!ws || !text) { resolve(false); return; }

      const body = JSON.stringify({
        workspace_id: ws,
        session_id: String(opts.sessionId || ""),
        card_id: String(opts.cardId || ""),
        policy_id: String(opts.policyId || opts.gateType || "policy"),
        gate_type: String(opts.gateType || "guardrails"),
        tool_name: String(opts.toolName || ""),
        summary: text.slice(0, 240),
        detail: String(opts.detail || text).slice(0, 360),
      });

      let done = false;
      const finish = (ok) => { if (!done) { done = true; resolve(ok); } };
      const timeoutMs = opts.timeoutMs ?? 450;

      const req = http.request({
        host: "127.0.0.1",
        port: opts.port ?? corePort(),
        path: "/tools/episodic.governance-violation",
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Content-Length": Buffer.byteLength(body),
        },
        timeout: timeoutMs,
      }, (res) => {
        res.resume();
        res.on("end", () => finish(true));
      });
      req.on("error", () => finish(false));
      req.on("timeout", () => { req.destroy(); finish(false); });
      req.write(body);
      req.end();
    } catch {
      resolve(false);
    }
  });
}
