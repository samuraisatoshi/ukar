/**
 * Canonical workspace resolver — single source of truth for all hooks and libs.
 * Priority: process.env.UKAR_WORKSPACE_ID → workspace.info(cwd) → ""
 *
 * resolveWorkspaceSync  — sync, uses execFileSync/curl (policy engine, guardrail helpers)
 * resolveWorkspaceAsync — async, uses fetch (gate hooks)
 */

import { execFileSync } from "node:child_process";

const UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
const CT_JSON = "Content-Type: application/json";

export function resolveWorkspaceSync(cwd) {
  if (process.env.UKAR_WORKSPACE_ID) return process.env.UKAR_WORKSPACE_ID;
  try {
    const raw = execFileSync("curl", [
      "-sf", "-X", "POST", `${UKAR_BASE}/tools/workspace.info`,
      "-H", CT_JSON,
      "-d", JSON.stringify({ directory: cwd ?? process.cwd() }),
    ], { stdio: "pipe", encoding: "utf8", timeout: 3000 });
    const info = JSON.parse(raw);
    return typeof info?.ID === "string" ? info.ID : "";
  } catch { return ""; }
}

export async function resolveWorkspaceAsync({ ukarBase = UKAR_BASE, cwd = process.cwd() } = {}) {
  if (process.env.UKAR_WORKSPACE_ID) return process.env.UKAR_WORKSPACE_ID;
  if (!cwd) return "";
  try {
    const res = await fetch(`${ukarBase}/tools/workspace.info`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ directory: cwd }),
      signal: AbortSignal.timeout(1500),
    });
    if (!res.ok) return "";
    const data = await res.json();
    return data.ID ?? "";
  } catch { return ""; }
}
