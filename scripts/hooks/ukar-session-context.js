#!/usr/bin/env node
/**
 * UKAR SessionStart context hook (CD-667, CD-966, CD-987).
 *
 * Orchestrates session context: static MCP topology + compact guardrails +
 * live workspace state (doing cards, active sprint goal, roadmap, last
 * session handoff summary). Fail-open — never blocks a session.
 */

import { readFileSync, writeFileSync, mkdirSync, renameSync } from "node:fs";
// ukar-core calls go through a2a-client.js (no shell; CD-A2A-WINDOWS-TRANSPORT).
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { homedir } from "node:os";
import { createRequire } from "node:module";

// CD-A2A-ANNOUNCE-UDS-TRUST: pull the CommonJS A2A client into this ES module so
// the roster announce goes over the authenticated UDS (peercred anchor) instead
// of raw TCP, keeping the enforcement baseline clean.
const a2aClient = createRequire(import.meta.url)("./a2a-client.js");

const CORE = process.env.UKAR_CORE_URL || "http://127.0.0.1:6583";
const CTX_DIR = join(dirname(fileURLToPath(import.meta.url)), "context");

function readCtx(name) {
  try {
    return readFileSync(join(CTX_DIR, name), "utf8").trim();
  } catch {
    return "";
  }
}

function payload() {
  try {
    return JSON.parse(readFileSync("/dev/stdin", "utf8"));
  } catch {
    return {};
  }
}

// Context epoch (CD-UKAR-RECEIPT-REFERENCE-CONTRACT): every SessionStart bumps
// ~/.ukar/session-epoch/<id>; the proxy dedupe ends when it changes. Name: [A-Za-z0-9._-].
function bumpEpoch(sessionId) {
  if (!sessionId) return;
  try {
    const dir = join(process.env.UKAR_EPOCH_DIR || join(homedir(), ".ukar", "session-epoch"));
    mkdirSync(dir, { recursive: true, mode: 0o700 });
    const file = join(dir, String(sessionId).replace(/[^A-Za-z0-9._-]/g, "_"));
    let n = 0;
    try {
      n = parseInt(readFileSync(file, "utf8"), 10) || 0;
    } catch {
      /* first epoch */
    }
    const tmp = `${file}.${process.pid}.tmp`;
    writeFileSync(tmp, String(n + 1), { mode: 0o600 });
    renameSync(tmp, file);
  } catch {
    /* fail-open: a hook never blocks a session */
  }
}

// corePost reaches ukar-core through the shared client (no shell, works on
// Windows). It returns the parsed JSON, or null when ukar-core is offline.
function corePost(tool, body) {
  return a2aClient.postTool(tool, body, { base: CORE, forceTCP: true, maxTime: 2 });
}

function liveState(cwd, sessionId) {
  const ws = corePost("workspace.info", { directory: cwd || process.cwd() });
  if (!ws || !ws.ID) {
    return "## Live state\nukar-core offline or workspace unresolved — run /healthcheck-ukar.";
  }
  // CD-1000: ukar-core confirmed online — announce session to A2A roster.
  // This is the reliable announce path: a2a-session.js (async) may have raced
  // before ukar-core was up; here we know the core responded.
  if (sessionId) {
    a2aClient.postTool("agent.roster-announce", { session_id: sessionId, cwd: cwd || process.cwd() });
  }
  const wsId = ws.ID;
  const wsLang = ws.PrimaryLanguage || "?";

  // Cards em doing
  const cards = corePost("kanban.card-list", { status: "doing", workspace_id: wsId });
  const doing =
    (cards && Array.isArray(cards.cards) ? cards.cards : [])
      .map((c) => `${c.id} (${c.title})`)
      .join("; ") || "none";

  // Sprint ativo: sprint-list + filtro client-side (sprint-get exige ID explícito)
  const allSprints = corePost("kanban.sprint-list", {});
  const activeSprint = Array.isArray(allSprints)
    ? allSprints.find((s) => s.status === "active" && s.goal)
    : null;
  const sprintLine = activeSprint
    ? `Sprint ${activeSprint.id}: ${activeSprint.goal}`
    : "";

  // Roadmap: primeira release in-progress ou planned com título
  const roadmapResp = corePost("roadmap.view", { workspaceId: wsId });
  let roadmapLine = "";
  const releases =
    roadmapResp && roadmapResp.data && Array.isArray(roadmapResp.data.releases)
      ? roadmapResp.data.releases
      : [];
  const activeRelease = releases.find(
    (r) => r.Release && (r.Release.status === "in-progress" || r.Release.status === "planned"),
  );
  if (activeRelease) {
    const rel = activeRelease.Release;
    const items = Array.isArray(activeRelease.Items) ? activeRelease.Items : [];
    const top2 = items
      .slice(0, 2)
      .map((i) => i.title || i.name)
      .filter(Boolean);
    roadmapLine =
      `Roadmap ${rel.version} (${rel.status}): ${rel.title}` +
      (top2.length ? ` — ${top2.join(" · ")}` : "");
  }

  // Handoff: resumo compacto da última sessão (endpoint adicionado em CD-988)
  const handoffResp = corePost("handoff.latest-summary", { workspace_id: wsId });
  const handoffSection =
    handoffResp && handoffResp.summary
      ? `## Last session\n${handoffResp.summary}`
      : "";

  // CD-1002: KB session load — top-5 published KBs como contexto markdown (fail-open)
  const kbResp = corePost("workspace.kb-session-load", { workspace_id: wsId, k: 5 });
  const kbSection = kbResp && kbResp.context_block ? kbResp.context_block : "";

  // CD-1002: Tips session load — top-8 tips via RAG semântico (fail-open)
  const tipResp = corePost("workspace.tip-session-load", { workspace_id: wsId, k: 8 });
  const tipSection = tipResp && tipResp.context_block ? tipResp.context_block : "";

  return [
    `## Live state`,
    `Workspace: ${wsId} (${wsLang}). Cards in doing: ${doing}.`,
    sprintLine,
    roadmapLine,
    handoffSection,
    kbSection,
    tipSection,
  ]
    .filter(Boolean)
    .join("\n");
}

function compactReanchor(cwd, sessionId) {
  const ws = corePost("workspace.info", { directory: cwd || process.cwd() });
  if (!ws || !ws.ID) return "";
  const wsId = ws.ID;
  const brief = corePost("episodic.reanchor-brief", {
    workspace_id: wsId,
    session_id: sessionId || "",
  });
  const resume = corePost("context.compact-resume", {
    workspace_id: wsId,
    session_id: sessionId || "",
    max_tokens: 220,
  });

  const parts = [];
  if (brief && typeof brief.markdown === "string" && brief.markdown.trim()) {
    parts.push(brief.markdown.trim());
  } else {
    parts.push(
      "## Post-compaction re-anchor\n" +
      "- Verify live card state with `kanban_card-get`. Do not trust memory for column status.\n" +
      "- Invariants: DDD/Hexagonal layers; <= 540 LOC/file; typed Ukar MCP tools + domainmap_rag-search before file_read-section.",
    );
  }
  if (resume && resume.packet && typeof resume.packet === "object") {
    const p = resume.packet;
    const extra = [];
    if (p.current_action) extra.push(`Next action: ${String(p.current_action).slice(0, 140)}`);
    if (Array.isArray(p.decisions) && p.decisions.length > 0) {
      extra.push(`Decisions: ${p.decisions.slice(0, 2).join("; ").slice(0, 180)}`);
    }
    if (Array.isArray(p.dead_ends) && p.dead_ends.length > 0) {
      extra.push(`Avoid dead ends: ${p.dead_ends.slice(0, 2).join("; ").slice(0, 180)}`);
    }
    if (extra.length > 0) parts.push(extra.join("\n"));
  }
  return parts.join("\n").slice(0, 1400);
}

function main() {
  const p = payload();
  bumpEpoch(p.session_id);
  const compactReminder =
    p.source === "compact"
      ? "Reminder after compaction: reply in English, ASD-STE100, short sentences. The rule covers cards, notes, commits, PRs and A2A messages."
      : "";
  const reanchorBlock =
    p.source === "compact" ? compactReanchor(p.cwd, p.session_id) : "";
  const ctx = [
    "# UKAR workspace — agent context",
    compactReminder,
    reanchorBlock,
    readCtx("topology.md"),
    readCtx("guardrails.md"),
    liveState(p.cwd, p.session_id),
  ]
    .filter(Boolean)
    .join("\n\n")
    .slice(0, 9800);
  process.stdout.write(
    JSON.stringify({
      hookSpecificOutput: { hookEventName: "SessionStart", additionalContext: ctx },
    }),
  );
  process.exit(0);
}

main();
