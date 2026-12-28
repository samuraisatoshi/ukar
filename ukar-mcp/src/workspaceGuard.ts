// Fail-closed workspace guard: a scoped call with no workspace is refused, never sent to a boot workspace.
// Spec: vault 12-Scope-Docs/CD-CORE-WORKSPACE-FAIL-CLOSED.md; the list mirrors internal/infra/httpapi/workspace_free_tools.go.

import type { McpToolError } from "./errors.js";

/** Exact names of the tools that need no workspace. Default deny: a prefix is not allowed. */
export const WORKSPACE_FREE_TOOLS: ReadonlySet<string> = new Set([
  "healthcheck", "bootstrap",
  "workspace.list", "workspace.register", "workspace.resolve", "workspace.resolve-path", "workspace.info", "workspace.import",
  "agent.roster", "agent.roster-announce", "agent.roster-deregister", "agent.iam",
  "agent.send", "agent.receive", "agent.broadcast", "agent.inbox-drain",
  "agent.inbox-status", "agent.credential-bootstrap", "agent.health", "agent.list",
  "agent.status",
  "oracle.audit", "oracle.consult", "oracle.coverage-audit", "oracle.digest-backfill",
  "oracle.digest-generate", "oracle.gaps-report", "oracle.guide-factory-approve",
  "oracle.guide-factory-batch", "oracle.guide-factory-list", "oracle.guide-factory-reject",
  "oracle.guide-factory-run", "oracle.health", "oracle.reindex", "oracle.reindex-status",
  "oracle.scaffold", "oracle.search-tools", "oracle.stale-mark", "oracle.stale-report",
  "oracle.stale-resolve", "oracle.tool-error-report",
  "rag.oracle-index", "rag.oracle-search",
  "config.get", "config.list", "config.set", "config.reset",
  "ai-config.get", "ai-config.set-role", "ai-config.set-provider", "ai-config.validate",
  "ref.put", "ref.read",
  "security.api-key-create", "security.api-key-list", "security.api-key-revoke",
  "provider.list", "provider.configure", "provider.test", "provider.revoke",
  "terminal.capabilities", "terminal.session-close", "terminal.session-input",
  "terminal.session-list", "terminal.session-resize", "terminal.session-start",
  "terminal.session-stream",
  "runbookforge.observe",
]);

const IMPLICIT_WORKSPACE_FIELD: Readonly<Record<string, string>> = {
  "workspace.update": "id",
  "workspace.relocate": "id",
  "workspace.delete": "id",
  "workspace.set-env": "id",
  "workspace.unset-env": "id",
  "workspace.set-active-env": "id",
  "workspace.rename": "oldId",
};

/** Extracts a trimmed non-empty workspace_id or workspaceId (or implicit id/oldId for the 6 workspace-entity tools). */
export function extractExplicitWorkspace(body: unknown, toolName?: string): string | null {
  if (body === null || typeof body !== "object") return null;
  const b = body as Record<string, unknown>;
  for (const key of ["workspace_id", "workspaceId"]) {
    const v = b[key];
    if (typeof v === "string") {
      const trimmed = v.trim();
      if (trimmed !== "") return trimmed;
    }
  }
  if (toolName) {
    const field = IMPLICIT_WORKSPACE_FIELD[toolName];
    if (field) {
      const v = b[field];
      if (typeof v === "string") {
        const trimmed = v.trim();
        if (trimmed !== "") return trimmed;
      }
    }
  }
  return null;
}

function explicitWorkspace(body: unknown, toolName?: string): boolean {
  return extractExplicitWorkspace(body, toolName) !== null;
}

/** True when the call needs a workspace and the body does not name one. */
export function needsResolvedWorkspace(name: string, body: unknown): boolean {
  if (WORKSPACE_FREE_TOOLS.has(name)) return false;
  return !explicitWorkspace(body, name);
}

function foldedStringValues(b: Record<string, unknown>, targetKey: string): string[] {
  const lowerTarget = targetKey.toLowerCase();
  const seen = new Set<string>();
  const out: string[] = [];
  for (const [k, v] of Object.entries(b)) {
    if (k.toLowerCase() !== lowerTarget || typeof v !== "string") continue;
    const trimmed = v.trim();
    if (!trimmed) continue;
    const lk = trimmed.toLowerCase();
    if (!seen.has(lk)) {
      seen.add(lk);
      out.push(trimmed);
    }
  }
  return out;
}

/**
 * Returns an error string when workspace identifiers conflict across body keys,
 * implicit entity fields, or strict UKAR_WORKSPACE_ID pinning.
 */
export function detectExplicitWorkspaceConflict(
  body: unknown,
  pinnedWorkspace: string | null,
  toolName?: string,
): string | null {
  if (body === null || typeof body !== "object") return null;
  const b = body as Record<string, unknown>;
  const explicitList = [
    ...foldedStringValues(b, "workspace_id"),
    ...foldedStringValues(b, "workspaceId"),
  ];
  const uniqueExplicit: string[] = [];
  const seenExp = new Set<string>();
  for (const v of explicitList) {
    const lk = v.toLowerCase();
    if (!seenExp.has(lk)) {
      seenExp.add(lk);
      uniqueExplicit.push(v);
    }
  }
  if (uniqueExplicit.length > 1) {
    return "workspace conflict: conflicting workspace_id values in arguments";
  }
  const explicit = uniqueExplicit[0] ?? null;
  let impVal: string | null = null;

  if (toolName) {
    const field = IMPLICIT_WORKSPACE_FIELD[toolName];
    if (field) {
      const impVals = foldedStringValues(b, field);
      if (impVals.length > 1) {
        return `workspace conflict: conflicting ${field} values in arguments`;
      }
      impVal = impVals[0] ?? null;
      if (explicit && impVal && explicit.toLowerCase() !== impVal.toLowerCase()) {
        return `workspace conflict: target ${field} "${impVal}" does not match workspace "${explicit}"`;
      }
    }
  }

  const pinned = pinnedWorkspace?.trim() ?? "";
  const target = explicit ?? impVal;
  if (
    process.env.UKAR_STRICT_WORKSPACE === "1" &&
    pinned !== "" &&
    target !== null &&
    pinned.toLowerCase() !== target.toLowerCase()
  ) {
    return `workspace conflict: pinned workspace "${pinned}" does not match argument workspace_id "${target}"`;
  }
  return null;
}

/** The error returned instead of a call with no workspace. */
export function unresolvedWorkspaceError(name: string, cwd: string): McpToolError {
  const text =
    `workspace not resolved: the folder ${cwd} is not in a registered workspace, ` +
    `or ukar-core did not answer. The call ${name} is refused, so that it does not ` +
    `write to a different workspace. Register this folder with workspace_register, ` +
    `give workspace_id in the call, or set UKAR_WORKSPACE_ID for this session.`;
  return { isError: true, content: [{ type: "text", text }] };
}
