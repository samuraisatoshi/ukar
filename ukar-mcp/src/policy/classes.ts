// Tool classes and budgets (CD-UKAR-RECEIPT-REFERENCE-CONTRACT). A wrong class changes a size only:
// every cut keeps the full text behind a ref. Verb rule: scan name words from the end.

export type ToolClass = "mutation" | "get" | "list" | "search" | "read" | "exec" | "other" | "raw";

export interface ClassBudget {
  readonly tokens: number;
  readonly rows?: number;
  readonly lines?: number;
  /** True for raw tools: never cut, never deduped. */
  readonly uncapped?: boolean;
}

/** Total cap of any default result, and the cap of an error, in tokens. */
export const TOTAL_TOKENS = 1500;
export const ERROR_TOKENS = 400;

export const CLASS_BUDGETS: Readonly<Record<ToolClass, ClassBudget>> = {
  mutation: { tokens: 60 },
  get: { tokens: 300 },
  list: { tokens: TOTAL_TOKENS, rows: 25 },
  search: { tokens: TOTAL_TOKENS, rows: 10 },
  read: { tokens: TOTAL_TOKENS, lines: 120 },
  exec: { tokens: TOTAL_TOKENS },
  other: { tokens: TOTAL_TOKENS },
  raw: { tokens: TOTAL_TOKENS, uncapped: true },
};

const words = (s: string): string[] => s.split(/\s+/).filter(Boolean);

const MUTATION_VERBS = words(`create add set update move delete remove assign start finish complete
  fail pass skip activate deactivate close record register deregister send write edit append seal
  approve reject promote merge rename reset purge prune import link unlink claim release cancel retry
  rollback trigger bind store rotate save push publish deprecate toggle upsert transfer apply kill
  abandon unblock replan swap decompose dispatch integrate seed bump init new select observe
  reconcile materialize spend score backtrack enrich escalate meet pause checkpoint handoff launch
  spawn subscribe unsubscribe announce iam broadcast message submit teardown bootstrap manage sync
  ingest scaffold snapshot ask answer decide think invoke logout auth trust feedback depends
  mark annotate comment commit tag label upload copy restore backup baseline reap drain open setup
  retype reassign op groom track unset patch retire revoke relocate waive`);
const GET_VERBS = words(`get show inspect status info view brief context profile health where
  resolve report stats metrics history summary wip field schema coverage frontier why compare diff
  dashboard topology graph matrix parity latest blocking map order dependents impact implementors
  references definition symbols recall fetch policies load who owned owns consumed version help
  guide types rollup bom deps lifecycle advisor efficacy runs changelog materials consumers preview
  state by doc lineage`);
const READ_VERBS = words("read snippet output ref");
const LIST_VERBS = words("list query backlog roster keys documents views entities candidates");
const SEARCH_VERBS = words("search find scan");
const EXEC_VERBS = words(`bash run analyze exec execute compile build test validate check audit
  engineer parse derive gen transpile
  lint plan assess detect eval consult route generate render export compress dedup reindex index
  backfill digest discover preflight drift gc reflexion verify spec federate conformance pty async
  infra region container cloudrun shell batch serve tui web pack obsidian harden mine`);

const VERB_RULES: ReadonlyMap<string, ToolClass> = new Map<string, ToolClass>([
  ...MUTATION_VERBS.map((v) => [v, "mutation"] as const),
  ...GET_VERBS.map((v) => [v, "get"] as const),
  ...READ_VERBS.map((v) => [v, "read"] as const),
  ...LIST_VERBS.map((v) => [v, "list"] as const),
  ...SEARCH_VERBS.map((v) => [v, "search"] as const),
  ...EXEC_VERBS.map((v) => [v, "exec"] as const),
]);

/** Kanban and context tools the core really wraps in a receipt (core teammate's list). */
export const RECEIPT_TOOLS: ReadonlySet<string> = new Set([
  "cardtask_create", "cardtask_move", "cardtask_update", "cardtask_validate", "cardtask_decompose",
  "cardtask_integrate", "kanban_card-move", "kanban_card-assign", "kanban_card-assign-epic",
  "kanban_card-assign-sprint", "kanban_card-criteria-add", "kanban_card-criteria-meet", "kanban_card-field-set",
  "kanban_card-update", "kanban_card-depends-on", "kanban_card-array-op", "kanban_gate-pass", "kanban_gate-skip",
  "kanban_gate-fail", "kanban_sprint-activate", "kanban_sprint-close", "context_note-add",
]);

/** File write tools the core wraps in a receipt (file teammate's list). */
export const FILE_WRITE_RECEIPT_TOOLS: ReadonlySet<string> = new Set([
  "file_create", "file_edit-lines", "file_edit-symbol", "file_append-section", "file_write-section",
  "file_add-heading", "file_add-bullet", "file_delete", "file_move",
]);

/** Tools that consume or return content: never cut, never deduped. */
export const RAW_TOOLS: ReadonlySet<string> = new Set([
  "agent_inbox-drain", "agent_inbox-status", "context_session-start", "context_session-list",
  "agent_think", "agent_spawn", "swarm_start", "swarm_status", "bootstrap", "system_bash-output",
  "system_bash", "rag_snippet", "ref_read", "context_compact-resume", "ontology_brief",
]);
const RAW_PREFIXES = ["handoff_", "pty_"] as const;

/** Explicit classes of the hot tools and of names the verb rule reads wrong. */
export const OVERRIDES: Readonly<Record<string, ToolClass>> = {
  episodic_precheck: "get",
  "episodic_quarantine-review": "exec",
  cardtask_get: "read",
  cardtask_list: "list",
  file_read: "read",
  "file_read-section": "read",
  file_search: "search",
  file_info: "get",
  "rag_oracle-search": "search",
  "domainmap_rag-search": "search",
  domainmap_query: "search",
  rag_search: "search",
  "vault_read-section": "read",
  "context_failed-attempt-record": "get",
  "kanban_card-get": "get",
  "kanban_card-list": "list",
  "kanban_sprint-list": "list",
  "kanban_next-step": "get",
  "kanban_next-work": "get",
  reflexion: "exec",
  healthcheck: "get",
  "tool-advisor": "get",
  "bash-analyze": "exec",
  "workspace_set-context": "other",
  "workspace_set-git-context": "other",
  "workspace_tip-bulk-load": "other",
  "icg_import-from-state": "other",
  "oracle_stale-resolve": "other",
  "azure-comment-resolve": "other",
  "deploy_reconcile-graph": "other",
  doc_summarize: "other",
  ddr_record: "other",
  ddr_review: "other",
  "formal-spec_proptest-scaffold": "other",
  "formal-spec_conformance-verify": "other",
};

/** Read tools whose core answer carries a hash and honours if_hash. */
const IF_HASH_TOOLS: ReadonlySet<string> = new Set(["file_read", "file_read-section"]);

/** Model-facing name: no mcp__server__ prefix, dots as underscores (file.read → file_read). */
export function normalizeToolName(name: string): string {
  return name.replace(/^mcp__.+?__/, "").replace(/\./g, "_");
}

export function isRawTool(name: string): boolean {
  const n = normalizeToolName(name);
  return RAW_TOOLS.has(n) || RAW_PREFIXES.some((p) => n.startsWith(p));
}

// Order: raw, receipt allowlist, overrides, verb rule. A mutation verb alone gives "other".
export function classifyOrUndefined(name: string): ToolClass | undefined {
  const n = normalizeToolName(name);
  if (isRawTool(n)) return "raw";
  if (RECEIPT_TOOLS.has(n) || FILE_WRITE_RECEIPT_TOOLS.has(n)) return "mutation";
  const fixed = OVERRIDES[n];
  if (fixed) return fixed;
  const parts = n.toLowerCase().split(/[_.-]+/).filter(Boolean);
  for (let i = parts.length - 1; i >= 0; i--) {
    const cls = VERB_RULES.get(parts[i] as string);
    if (cls) return cls === "mutation" ? "other" : cls;
  }
  return undefined;
}

/** Class of a tool; an unknown tool runs as "other" (the manifest test fails on it). */
export function classify(name: string): ToolClass {
  return classifyOrUndefined(name) ?? "other";
}

/** Budget of a tool's class. */
export function budgetOf(name: string): ClassBudget {
  return CLASS_BUDGETS[classify(name)];
}

export function supportsIfHash(name: string): boolean {
  return IF_HASH_TOOLS.has(normalizeToolName(name));
}

export interface ManifestEntry {
  readonly class: ToolClass;
  readonly tokens: number;
}

export interface ToolManifest {
  readonly version: 1;
  readonly accounting: string;
  readonly total_tokens: number;
  readonly error_tokens: number;
  readonly classes: Readonly<Record<ToolClass, ClassBudget>>;
  readonly tools: Readonly<Record<string, ManifestEntry>>;
}

/** Builds the manifest for the given registered names; throws on an unclassified tool. */
export function buildManifest(names: readonly string[]): ToolManifest {
  const tools: Record<string, ManifestEntry> = {};
  for (const raw of [...new Set(names.map(normalizeToolName))].sort()) {
    const cls = classifyOrUndefined(raw);
    if (!cls) throw new Error(`unclassified tool: ${raw}`);
    tools[raw] = { class: cls, tokens: CLASS_BUDGETS[cls].tokens };
  }
  return {
    version: 1,
    accounting: "ceil(chars of the serialized JSON result / 4)",
    total_tokens: TOTAL_TOKENS,
    error_tokens: ERROR_TOKENS,
    classes: CLASS_BUDGETS,
    tools,
  };
}
