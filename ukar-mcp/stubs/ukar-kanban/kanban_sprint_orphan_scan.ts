// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.
// Server: ukar-kanban  Tool: kanban.sprint-orphan-scan
// Regenerate: tsx scripts/gen-stubs.ts

export const toolName = "kanban.sprint-orphan-scan" as const;
/** Scan the workspace for cards whose sprint_id no longer resolves to a real sprint (kb_cards.sprint_id has no FK constraint, so a deleted sprint leaves cards silently orphaned) and reassign them to the SP-ORPHAN sentinel sprint, created on demand. Idempotent — a second run reassigns nothing new. No parameters; scoped by the request's workspace. */
export type Input = Record<string, never>;

// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as
// unknown until output schemas exist (EP-071 W2+).
export type Output = unknown;

export type Fn = (input: Input) => Promise<Output>;
