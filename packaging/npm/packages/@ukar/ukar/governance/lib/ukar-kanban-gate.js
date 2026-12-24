/**
 * UKAR shared kanban gate — client-neutral.
 *
 * checkGate(opts)       → { allowed: boolean, message?: string }
 * checkReviewGate(opts) → { allowed: boolean, message?: string }
 *
 * checkReviewGate adds `taskId: string` to opts.
 * Fails open when UKAR is unreachable or unit.name is not a recognisable Go package
 * (asymmetric vs checkGate, which fails closed — review-gate is advisory).
 */

import { readdirSync, readFileSync, existsSync } from "node:fs";
import { execSync } from "node:child_process";
import { join } from "node:path";


const DEFAULT_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;
const REPO_ROOT = new URL("../../", import.meta.url).pathname.replace(/\/$/, "");

async function fetchDoingCard({ ukarBase = DEFAULT_BASE, workspaceId = "" } = {}) {
  try {
    const res = await fetch(`${ukarBase}/tools/kanban.card-list`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        status: "doing",
        ...(workspaceId ? { workspace_id: workspaceId } : {}),
      }),
      signal: AbortSignal.timeout(1500),
    });
    if (!res.ok) return null;
    const data = await res.json();
    return data.cards?.length > 0 ? data.cards[0] : null;
  } catch {
    return null;
  }
}

async function fetchCardtask({ ukarBase = DEFAULT_BASE, workspaceId = "", taskId = "" } = {}) {
  try {
    const res = await fetch(`${ukarBase}/tools/cardtask.get`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...(workspaceId ? { "X-Ukar-Workspace": workspaceId } : {}),
      },
      body: JSON.stringify({ id: taskId }),
      signal: AbortSignal.timeout(2000),
    });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

// strip optional .SymbolName suffix: "domain/cardtask.CardTask" → "domain/cardtask"
function extractPkgPath(name) {
  if (typeof name !== "string") return "";
  const dot = name.lastIndexOf(".");
  const slash = name.lastIndexOf("/");
  return dot > slash ? name.slice(0, dot) : name;
}

function isGoPackagePath(name) {
  const pkg = extractPkgPath(name);
  // allow hyphens (e.g. github.com/samuraisatoshi/ukar/internal/...) — Go module paths use them
  return /^[a-z][a-z0-9_-]*(?:\/[a-z][a-z0-9_-]*)+$/.test(pkg);
}

function findTestFiles(pkgPath) {
  const abs = join(REPO_ROOT, pkgPath);
  if (!existsSync(abs)) return [];
  try {
    return readdirSync(abs).filter(f => f.endsWith("_test.go"));
  } catch {
    return [];
  }
}

function runGoTest(pkgPath) {
  try {
    execSync(`go test -count=1 -timeout 30s ./${pkgPath}/...`, {
      cwd: REPO_ROOT,
      timeout: 35_000,
      stdio: "pipe",
    });
    return { passed: true };
  } catch (e) {
    if (e.signal === "SIGTERM" || e.code === "ETIMEDOUT") {
      return { passed: false, output: `test run timed out (>35s) — run manually: go test ./${pkgPath}/...` };
    }
    const out = (e.stdout?.toString() ?? "") + (e.stderr?.toString() ?? "");
    return { passed: false, output: out.substring(0, 400) };
  }
}

function detectSilentSwallow(pkgPath) {
  const abs = join(REPO_ROOT, pkgPath);
  if (!existsSync(abs)) return null;
  try {
    for (const file of readdirSync(abs).filter(f => f.endsWith(".go") && !f.endsWith("_test.go"))) {
      const lines = readFileSync(join(abs, file), "utf8").split("\n");
      for (let i = 0; i < lines.length - 2; i++) {
        const cur = lines[i].trim();
        const next = lines[i + 1]?.trim() ?? "";
        const close = lines[i + 2]?.trim() ?? "";
        if (
          (cur === "if err != nil {" || cur === "if err != nil{") &&
          (next === "return nil" || next === "return nil, nil") &&
          close === "}"
        ) {
          return { file, lineNum: i + 1 };
        }
      }
    }
  } catch {
    return null;
  }
  return null;
}

// CD-986/CD-1004: re-exported from canonical resolver.
export { resolveWorkspaceAsync as resolveWorkspaceId } from "./ukar-workspace-resolver.js";

// Epic IDs that require ICG compliance gate before card-move → done.
const IAC_EPIC_IDS = new Set(["EP-105", "EP-103", "EP-104"]);

async function fetchCardById({ ukarBase, cardId }) {
  try {
    const res = await fetch(`${ukarBase}/tools/kanban.card-get`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: cardId }),
      signal: AbortSignal.timeout(2000),
    });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

async function callICGGateCheck({ ukarBase, workspaceId, sessionId, env }) {
  try {
    const res = await fetch(`${ukarBase}/tools/icg.gate-check`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-Ukar-Session-ID": sessionId,
        ...(workspaceId ? { "X-Ukar-Workspace": workspaceId } : {}),
      },
      body: JSON.stringify({ env }),
      signal: AbortSignal.timeout(3000),
    });
    if (!res.ok) return { ok: true }; // fail-open on HTTP error
    return await res.json();
  } catch {
    return { ok: true }; // fail-open when ICG unreachable
  }
}

/**
 * checkICGGate: block card-move→done for IaC cards when the ICG compliance gate is closed.
 * Fails OPEN when UKAR or ICG is unreachable — never blocks non-IaC cards.
 */
export async function checkICGGate({ ukarBase = DEFAULT_BASE, workspaceId = "", cardId = "" } = {}) {
  if (!cardId) return { allowed: true };

  const card = await fetchCardById({ ukarBase, cardId });
  if (!card) return { allowed: true }; // fail-open

  const epicId = card.epic_id ?? "";
  const labels = Array.isArray(card.labels) ? card.labels : [];
  const isIaC = IAC_EPIC_IDS.has(epicId) || labels.some(l => /^iac$/i.test(l));
  if (!isIaC) return { allowed: true }; // not IaC — no overhead

  const sessionId = `kanban-gate:${cardId}`;
  const result = await callICGGateCheck({ ukarBase, workspaceId, sessionId, env: "prod" });

  if (result.ok === false) {
    const violations = result.violations?.join("\n  ") || result.missing_checks?.join("\n  ") || "gate closed";
    return {
      allowed: false,
      message:
        `[icg.gate-check] ICG compliance gate is CLOSED for env=prod.\n` +
        `Violations:\n  ${violations}\n` +
        `Resolve compliance violations before closing this IaC card (${cardId}).\n` +
        `Full report: POST ${ukarBase}/tools/icg.compliance-report {"env":"prod"}`,
    };
  }
  return { allowed: true };
}


/**
 * Check whether a doing card exists for the given workspace.
 * Fails CLOSED when UKAR is unreachable — mutations require an active card.
 */
export async function checkGate({ ukarBase = DEFAULT_BASE, workspaceId = "" } = {}) {
  const card = await fetchDoingCard({ ukarBase, workspaceId });
  if (card !== null) return { allowed: true };
  return {
    allowed: false,
    message:
      "[kanban.gate-check] No card in 'doing' status.\n" +
      "Code mutations require an active kanban card.\n" +
      "Start a card first: /start-card CD-XXX\n" +
      "Emergency bypass: set UKAR_RECOVERY_MODE=1",
  };
}

function gitDiffForReview() {
  try {
    return execSync("git diff HEAD", { cwd: REPO_ROOT, maxBuffer: 5_000_000 }).toString().trim();
  } catch {
    return "";
  }
}

// Parses `git diff HEAD` output for the paths of files touched (added or
// modified) — same diff text checkAntagonistGate already recomputes live, no
// separate git call needed.
function extractDiffPaths(diff) {
  const paths = [];
  for (const line of diff.split("\n")) {
    const m = /^diff --git a\/(.+?) b\/(.+)$/.exec(line);
    if (m) paths.push(m[2]);
  }
  return paths;
}

async function fetchAdhocKBEntries({ ukarBase, workspaceId }) {
  try {
    const res = await fetch(`${ukarBase}/tools/workspace.kb-list`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ workspace_id: workspaceId, status: "published", tags: ["adhoc"] }),
      signal: AbortSignal.timeout(2000),
    });
    if (!res.ok) return null;
    const data = await res.json();
    return Array.isArray(data) ? data : data?.entries ?? data?.data ?? null;
  } catch {
    return null;
  }
}

/**
 * Ad-hoc coverage gate: block cardtask_move→review when the diff touches a
 * file under an ad-hoc/ directory (any depth) that no published KB entry tagged "adhoc" lists via
 * a "path:<file>" tag (CD-ADHOC-COVERAGE-GATE / EP-ADHOC-PROBLEM-CATALOG).
 *
 * path: is NEVER a dedup key — sessions solving the same problem tend to name
 * the script differently, so exact-path matching would miss real duplicates.
 * The gate only checks a positive, verifiable fact ("does SOME published
 * adhoc entry already know about this exact file"), never whether a search
 * happened — a write-time "prove you searched" gate would be gameable by a
 * throwaway query, this checkpoint cannot be satisfied without an actual
 * published entry.
 *
 * Fails OPEN when UKAR/KB is unreachable (same asymmetry as
 * checkReviewGate/checkAntagonistGate — advisory, never blocks on infra
 * instability) and no-ops immediately when the diff touches no ad-hoc path.
 */
export async function checkAdhocCoverageGate({ ukarBase = DEFAULT_BASE, workspaceId = "", taskId = "", diffOverride } = {}) {
  if (!taskId) return { allowed: true };

  const diff = diffOverride !== undefined ? diffOverride : gitDiffForReview();
  if (!diff) return { allowed: true };

  const adhocPaths = extractDiffPaths(diff).filter(p => /(^|\/)ad-hoc\//.test(p));
  if (adhocPaths.length === 0) return { allowed: true }; // gate doesn't apply to this diff

  const entries = await fetchAdhocKBEntries({ ukarBase, workspaceId });
  if (!entries) return { allowed: true }; // UKAR/KB unreachable → fail-open

  const covered = new Set();
  for (const entry of entries) {
    for (const tag of entry?.tags ?? []) {
      if (typeof tag === "string" && tag.startsWith("path:")) covered.add(tag.slice(5));
    }
  }

  const uncovered = adhocPaths.filter(p => !covered.has(p));
  if (uncovered.length === 0) return { allowed: true };

  return {
    allowed: false,
    message:
      `[kanban.adhoc-coverage-gate] Arquivo(s) ad-hoc sem entry de KB publicada cobrindo o path:\n` +
      uncovered.map(p => `  - ${p}`).join("\n") + "\n" +
      `Antes de mover para review: workspace_kb-search(tags:["adhoc"]) pelo problema — achou entry equivalente, workspace_kb-update apendando "path:<arquivo>"; não achou, workspace_kb-add(tags:["adhoc","path:<arquivo>"]) + workspace_kb-publish.`,
  };
}

async function callAntagonistChallenge({ ukarBase, problemContext, resolutionPremise, producedResolution }) {
  try {
    const res = await fetch(`${ukarBase}/tools/kanban.antagonist-challenge`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        problem_context: problemContext,
        resolution_premise: resolutionPremise,
        produced_resolution: producedResolution,
      }),
      // Haiku via claude-cli routinely takes 20-40s; give it real room.
      signal: AbortSignal.timeout(90_000),
    });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

// Truncates to maxLen chars, marking truncation — qa_ask.question is capped at 500.
function truncate(text, maxLen) {
  if (text.length <= maxLen) return text;
  return text.slice(0, maxLen - 1) + "…";
}

// Escalates a refuted/indeterminate verdict via the existing sessionqa channel
// (POST /tools/qa_ask) — no new escalation channel. Best-effort: a failure here
// never changes the gate's allowed/blocked outcome, only means no QAItem was
// created for a human to later triage via qa_list/qa_status.
async function escalateAntagonistVerdict({ ukarBase, taskId, targetAgent, question }) {
  try {
    await fetch(`${ukarBase}/tools/qa_ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        channel: "antagonist-gate",
        slug: taskId,
        question: truncate(question, 500),
        target_agent: targetAgent || "AGENTIC-BUILDER",
        asked_by: "antagonist-gate",
      }),
      signal: AbortSignal.timeout(3000),
    });
  } catch {
    // best-effort — see doc comment above
  }
}

// Persists every antagonist verdict (refuted/not_refuted/indeterminate) as a
// searchable KB draft so "what did the antagonist check and conclude for this
// cardtask" stays answerable after the fact (POST /tools/workspace.kb-add).
// Best-effort: a failure here never changes the gate's allowed/blocked outcome.
async function persistAntagonistTrace({ ukarBase, workspaceId, taskId, cardId, resolutionPremise, verdict }) {
  const solution =
    verdict.outcome === "not_refuted"
      ? "not_refuted — nenhum achado; gate liberado automaticamente."
      : verdict.outcome === "refuted"
      ? `refuted (confiança ${verdict.confidence}): ${(verdict.findings || []).join(" | ")}`
      : `indeterminate (${verdict.indeterminate_kind ?? "motivo desconhecido"}): ${verdict.reason ?? ""}`;
  try {
    await fetch(`${ukarBase}/tools/workspace.kb-add`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        workspace_id: workspaceId,
        problem: truncate(resolutionPremise, 2000),
        solution: truncate(solution, 2000),
        tags: [taskId, cardId, "antagonist-trace"].filter(Boolean),
      }),
      signal: AbortSignal.timeout(3000),
    });
  } catch {
    // best-effort — see doc comment above
  }
}

/**
 * Antagonist gate: block cardtask_move→review when the post-production
 * antagonist (CD-ANTAGONIST-SKILL-CONTRACT) refutes the cardtask's own
 * postconditions against the artefact actually produced, or cannot reach a
 * verdict at all. There is no persisted gate/hash here on purpose: the diff
 * is recomputed live on every attempt (git diff HEAD, same mechanism
 * checkReviewGate already uses for go test), so a stale pass is not a
 * possible failure mode — the check is always against the current artefact.
 *
 * Fails OPEN only when there is nothing to challenge yet: UKAR unreachable,
 * the cardtask has no authored postconditions (no premise to attack — this
 * also nudges TaskContract authors toward filling postconditions, since
 * grooming already flags their absence), or there is no uncommitted diff.
 * Fails CLOSED on every verdict the antagonist actually reaches: `refuted`
 * blocks with the findings, and `indeterminate` blocks too — a model
 * failure or off-schema response must never read as clearance.
 */
export async function checkAntagonistGate({ ukarBase = DEFAULT_BASE, workspaceId = "", taskId = "", diffOverride } = {}) {
  if (!taskId) return { allowed: true };

  const task = await fetchCardtask({ ukarBase, workspaceId, taskId });
  if (!task) return { allowed: true }; // UKAR unreachable → fail-open

  const postconditions = task.contract?.postconditions;
  if (!Array.isArray(postconditions) || postconditions.length === 0) {
    return { allowed: true }; // no premise authored — nothing to challenge yet
  }

  // diffOverride is a test-only seam (production callers never pass it) —
  // production always recomputes the diff live via gitDiffForReview().
  const diff = diffOverride !== undefined ? diffOverride : gitDiffForReview();
  if (!diff) return { allowed: true }; // nothing produced — nothing to challenge

  const cardId = task.card_id ?? task.contract?.card_id ?? "";
  const card = cardId ? await fetchCardById({ ukarBase, cardId }) : null;
  const problemContext = card?.description || task.contract?.card_summary || "";
  const resolutionPremise = postconditions.join(" ");

  const verdict = await callAntagonistChallenge({
    ukarBase,
    problemContext,
    resolutionPremise,
    producedResolution: diff,
  });
  if (!verdict) return { allowed: true }; // antagonist endpoint unreachable → fail-open (advisory)

  // Trace persists for every verdict reached — including not_refuted, whose
  // own "sem achados" verdict is the evidence the gate passed automatically.
  await persistAntagonistTrace({ ukarBase, workspaceId, taskId, cardId, resolutionPremise, verdict });

  if (verdict.outcome === "refuted") {
    await escalateAntagonistVerdict({
      ukarBase,
      taskId,
      targetAgent: card?.agent,
      question: `Antagonista refutou ${taskId}: ${(verdict.findings || []).join(" | ")}`,
    });
    return {
      allowed: false,
      message:
        `[kanban.antagonist-gate] O antagonista pós-produção refutou a premissa da cardtask ${taskId}.\n` +
        `Achados:\n  - ${(verdict.findings || []).join("\n  - ")}\n` +
        `Confiança: ${verdict.confidence}\n` +
        `Resolva o achado antes de mover para review, ou documente explicitamente por que é aceitável.`,
    };
  }
  if (verdict.outcome === "indeterminate") {
    await escalateAntagonistVerdict({
      ukarBase,
      taskId,
      targetAgent: card?.agent,
      question: `Antagonista indeterminado em ${taskId} (${verdict.indeterminate_kind ?? "motivo desconhecido"}): ${verdict.reason ?? ""}`,
    });
    return {
      allowed: false,
      message:
        `[kanban.antagonist-gate] O antagonista não conseguiu julgar a cardtask ${taskId} (${verdict.indeterminate_kind ?? "motivo desconhecido"}).\n` +
        `${verdict.reason ?? ""}\n` +
        `Falha de julgamento nunca libera automaticamente — revise manually antes de mover para review, ou tente novamente.`,
    };
  }
  return { allowed: true }; // not_refuted — only outcome that actually clears
}

/**
 * Review gate: block cardtask_move→review when unit tests are missing, failing,
 * or silent-swallow fallback patterns exist in the package under review.
 * Fails OPEN when UKAR is unreachable or unit.name is not a Go package path.
 */
export async function checkReviewGate({ ukarBase = DEFAULT_BASE, workspaceId = "", taskId = "" } = {}) {
  if (!taskId) return { allowed: true };

  const task = await fetchCardtask({ ukarBase, workspaceId, taskId });
  if (!task) return { allowed: true }; // UKAR unreachable → fail-open

  const unitName = task.contract?.unit?.name;
  if (!isGoPackagePath(unitName)) return { allowed: true }; // not a Go package path → skip
  const pkgPath = extractPkgPath(unitName);

  const testFiles = findTestFiles(pkgPath);
  if (testFiles.length === 0) {
    return {
      allowed: false,
      message:
        `[kanban.review-gate] No *_test.go found for task ${taskId}.\n` +
        `Package: ${pkgPath}\n` +
        `Write unit tests before moving to review.`,
    };
  }

  const result = runGoTest(pkgPath);
  if (!result.passed) {
    return {
      allowed: false,
      message:
        `[kanban.review-gate] Unit tests failing for task ${taskId}.\n` +
        `Package: ${pkgPath}\n` +
        `Fix tests before review.\n${result.output}`,
    };
  }

  const fallback = detectSilentSwallow(pkgPath);
  if (fallback) {
    return {
      allowed: false,
      message:
        `[kanban.review-gate] Silent-swallow pattern detected in task ${taskId}.\n` +
        `File: ${pkgPath}/${fallback.file}:${fallback.lineNum}\n` +
        `Pattern: if err != nil { return nil } — propagate or log the error.`,
    };
  }

  return { allowed: true };
}
