/**
 * UKAR shared guardrail policy engine — client-neutral.
 * See: vault://KB/design-invariants
 *
 * evaluatePolicy(event) → [{id, message}]  (empty = allow)
 *
 * Normalized event:
 *   client   : 'claude-code' | 'opencode'
 *   toolName : semantic tool type ('Write' | 'Edit' | 'Read' | 'Bash' | raw name)
 *   args     : { file_path?, command?, ... }
 *   cwd      : string
 */

import { existsSync, readFileSync, realpathSync } from "node:fs";
import { resolve as resolvePath, dirname, basename, sep as PATH_SEP } from "node:path";
import { homedir } from "node:os";
import { execSync, execFileSync } from "node:child_process";
import { resolveWorkspaceSync } from "./ukar-workspace-resolver.js";
import {
  SHELL_TOOLS, getShellText, commandSkeleton, findShellCodeFileWrite,
  SENSITIVE_FILE_PATTERNS,
} from "./ukar-policy-shell.js";
import { annotateToolNames } from "./ukar-tool-ref.js";
import { checkWorkspaceBoundary } from "./ukar-workspace-boundary.js";
import { evaluateShuntRead, resolveShuntConfig } from "./ukar-shunt.js";

export { findShellCodeFileWrite };



// ── Helpers ───────────────────────────────────────────────────────────────────

const PROTECTED_BRANCHES = new Set(["main", "master", "staging"]);
const MUTATION_TOOLS = new Set(["Write", "Edit"]);

const CT_JSON = "Content-Type: application/json";

let _cachedBranch;
function getCurrentBranch() {
  if (_cachedBranch !== undefined) return _cachedBranch;
  try {
    _cachedBranch = execFileSync("git", ["rev-parse", "--abbrev-ref", "HEAD"], {
      stdio: "pipe", encoding: "utf8", timeout: 2000,
    }).trim();
  } catch { _cachedBranch = null; }
  return _cachedBranch;
}

// getRepoToplevel (CD-GUARDRAIL-NATIVE-TOOL-REDIRECT): caminho absoluto da
// raiz do repo git do cwd corrente, cacheado. Policies de "path gerenciado"
// usam isso pra decidir se um arquivo está DENTRO do workspace que o
// guardrail governa — sem isso, uma policy que olha só a EXTENSÃO bloqueia
// também arquivos fora do repo inteiramente (ex.: memória do Claude Code em
// ~/.claude/projects/.../memory/*.md), caso real confirmado em sessão.
let _cachedToplevel;
function getRepoToplevel() {
  if (_cachedToplevel !== undefined) return _cachedToplevel;
  try {
    const raw = execFileSync("git", ["rev-parse", "--show-toplevel"], {
      stdio: "pipe", encoding: "utf8", timeout: 2000,
    }).trim();
    // `git rev-parse` resolves symlinks in its output (e.g. macOS /tmp ->
    // /private/tmp); realpathSync keeps the comparison in isInsideManagedRepo
    // on the SAME side of that resolution, or the two paths mismatch purely
    // on a symlink segment neither side actually cares about.
    _cachedToplevel = realpathSync(raw);
  } catch { _cachedToplevel = null; }
  return _cachedToplevel;
}

// realpathOrResolved: realpath quando o caminho existe; quando não existe
// (arquivo ainda não criado) ou dá erro, cai pro ancestral mais próximo que
// existe, resolvendo symlinks até onde dá e mantendo o resto — nunca lança.
function realpathOrResolved(resolved) {
  try {
    return realpathSync(resolved);
  } catch {
    const parent = dirname(resolved);
    if (parent === resolved) return resolved; // raiz do filesystem
    return realpathOrResolved(parent) + PATH_SEP + basename(resolved);
  }
}

// isInsideManagedRepo: true só quando path resolve para dentro da raiz do
// repo git corrente. Indeterminado (sem git, path vazio) devolve false —
// fail-open no sentido de NÃO aplicar a policy de redirect, nunca no sentido
// de deixar de aplicar uma policy de segurança.
function isInsideManagedRepo(path) {
  if (!path) return false;
  const toplevel = getRepoToplevel();
  if (!toplevel) return false;
  // "~" não é expandido por path.resolve — tratado literalmente, "~/foo"
  // vira "<cwd>/~/foo", que por acidente começa com o toplevel e pareceria
  // "dentro do repo" mesmo apontando pra fora (ex.: ~/.claude/projects/...).
  const expanded = path === "~" || path.startsWith("~/") ? homedir() + path.slice(1) : path;
  const resolved = realpathOrResolved(resolvePath(expanded));
  return resolved === toplevel || resolved.startsWith(toplevel + PATH_SEP);
}

function getFilePath(args) {
  return typeof args?.file_path === "string" ? args.file_path : null;
}

function getCommand(args) {
  return typeof args?.command === "string" ? args.command : null;
}

// CD-GOV-POLICY-UKAR-RUN-LOGS: runbook run records and step logs live under ~/.ukar/runbook-runs/<run>/.
const UKAR_RUN_LOG_DIR_RE = /\/\.ukar\/runbook-runs\//;
const UKAR_RUN_LOG_BASH_RE =
  /(?:^|[;&]|&&|\|\|)\s*(?:sudo\s+)?(?:cat|head|tail|less|more|bat|grep|egrep|rg|sed|awk|wc|jq)\s+[^|;&\n]*?[^\s'"|;&]*\/\.ukar\/runbook-runs\/[^\s'"|;&]*/i;
const UKAR_RUN_LOG_REDIRECT =
  "UKAR runbook run logs: use mcp__ukar-system__runbook_runs (run summary and per-step log_path), " +
  "then mcp__ukar-code__file_read on the log_path. If the path is outside the workspace, register " +
  "~/.ukar/runbook-runs once with mcp__ukar-workspace__workspace_external-path-add, then retry.";

const UKAR_BASE = `http://127.0.0.1:${process.env.UKAR_ADDR?.split(":")[1] ?? "6583"}`;

// CD-918: Use execFileSync with array args to prevent shell injection.
function curlPost(url, body) {
  return execFileSync("curl", [
    "-sf", "-X", "POST", url,
    "-H", CT_JSON,
    "-d", JSON.stringify(body),
  ], { stdio: "pipe", encoding: "utf8", timeout: 3000 });
}

function curlGet(url) {
  return execFileSync("curl", ["-sf", url], { stdio: "pipe", encoding: "utf8", timeout: 2000 });
}




function fetchDoingCardsSync(workspaceId) {
  try {
    const raw = curlPost(`${UKAR_BASE}/tools/kanban.card-list`, { status: "doing", workspace_id: workspaceId });
    return JSON.parse(raw).cards ?? [];
  } catch { return null; } // null = fail-open (ukar-core unreachable)
}


// logViolationToKB (CD-GUARDRAIL-BASH-FILE-MUTATION-GAP): every blocked
// violation becomes a searchable draft entry in the workspace KB instead of
// just a stderr line that disappears — so the next session's
// workspace_kb-search/rag_oracle-search actually surfaces it before it tries
// the same thing. Best-effort and fail-open: a KB-write failure (ukar-core
// unreachable, timeout, 4xx/5xx) must never throw past this function or
// change the real block/allow decision, which has already been made by the
// time this runs. Logs the SKELETON, never the raw command — a heredoc body
// or quoted literal may carry file contents or secrets, and only the shape
// of the command is needed to recognise the pattern later.
function logViolationToKB(event, violation) {
  try {
    const workspaceId = resolveWorkspaceSync(event.cwd);
    if (!workspaceId) return;
    const skeleton = commandSkeleton(getShellText(event.args) ?? "").slice(0, 500);
    curlPost(`${UKAR_BASE}/tools/workspace.kb-add`, {
      workspace_id: workspaceId,
      problem: `Guardrail violation [${violation.id}] em ${event.toolName}: ${violation.message.split("\n")[0]}`,
      solution: `Bloqueado pelo hook em ${new Date().toISOString()}. Comando (esqueleto, sem conteúdo literal): ${skeleton}`,
      tags: ["guardrail-violation", violation.id],
    });
  } catch { /* fail-open: a KB-write failure must never affect hook behavior */ }
}


// ── Policy registry ───────────────────────────────────────────────────────────


// SHELL_WRITE_MANAGED_RE (CD-GUARDRAIL-SHELL-CODE-WRITE-BLOCK): managed file
// types a shell-interpreter write should be redirected to a typed UKAR tool —
// code source PLUS typed config. Broader than kanban.require-active-cardtask's
// CODE_RE on purpose: .tf/.yaml/.toml/.json/.md have dedicated tools and were
// the confirmed bypass (python open('main.tf','w')).
const SHELL_WRITE_MANAGED_RE =
  /\.(?:go|ts|tsx|js|mjs|cjs|py|cs|java|kt|rs|rb|php|swift|tf|ya?ml|toml|json|xml|gradle|plist|ini|properties|md)$/i;

// shellWriteRedirectMessage routes by extension to the right UKAR write tool.
function shellWriteRedirectMessage(path) {
  const base = "escrita de arquivo gerenciado via interpretador de shell (python open('w'/'a') / sed -i / perl -i / ruby -i) é bloqueada — use a tool UKAR tipada. ";
  const tail = " Emergency: /recovery-mode on.";
  if (/\.tf$/i.test(path)) return base + "Para .tf: mcp__ukar-infra__terraform_set / terraform_add-resource / terraform_vars-set." + tail;
  if (/\.ya?ml$/i.test(path)) return base + "Para .yaml: mcp__ukar-data__data-yaml-set." + tail;
  if (/\.toml$/i.test(path)) return base + "Para .toml: mcp__ukar-data__toml_set." + tail;
  if (/\.json$/i.test(path)) return base + "Para .json: mcp__ukar-data__data-json-set / json_* tools." + tail;
  if (/\.md$/i.test(path)) return base + (path.includes("obsidian-vault/") ? "Para docs do vault: mcp__ukar-code__vault_write-section." : "Para .md: mcp__ukar-code__file_write-section.") + tail;
  return base + "Use mcp__ukar-code__file_edit-lines / file_edit-symbol / file_write-section / file_create." + tail;
}

export const POLICIES = [
  {
    id: "file.block-csv-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path?.endsWith(".csv"))
        return "Use mcp__ukar-data__data_csv-query instead of reading CSV files directly";
      return null;
    },
  },
  {
    id: "file.block-yaml-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path && (path.endsWith(".yaml") || path.endsWith(".yml")))
        return "Use mcp__ukar-data__data-yaml-get instead of reading YAML files directly";
      return null;
    },
  },
  {
    id: "file.block-env-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path && (path.endsWith(".env") || path.includes(".env.")))
        return "Never read .env files directly — they may contain secrets";
      return null;
    },
  },
  {
    // CD-GUARDRAIL-UKAR-LOG-READ-REDIRECT: UKAR's own generated temp logs
    // (/tmp/ukar-pty-<id>-<ts>.log from workspace_pty_runner.go, domainmap
    // analyze's /tmp/ukar-analyze-<id>.log, etc.) were exempt from every other
    // native-read policy below because isInsideManagedRepo(path) is false for
    // /tmp — exempt on purpose back when file_read-section had no way to
    // reach outside the workspace. CD-WORKSPACE-EXTERNAL-PATH-REGISTRY closed
    // that gap (register the path once via workspace_external-path-add, then
    // file_read-section works), so this policy does NOT gate on
    // isInsideManagedRepo — it matches the "ukar-*.log" basename UKAR itself
    // always uses, regardless of which directory it landed in. A third-party
    // .log with no "ukar-" prefix (e.g. /var/log/system.log) is left alone —
    // there's no UKAR tool equivalent for those, same reasoning as the .md
    // exception above.
    id: "file.block-ukar-log-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path && UKAR_RUN_LOG_DIR_RE.test(path)) return UKAR_RUN_LOG_REDIRECT;
      if (!path || !/\/(?:ukar|ukar)-[a-z0-9-]+\.log$/i.test(path)) return null;
      return (
        "Use mcp__ukar-code__file_read-section to read UKAR-generated log files. " +
        "If the path is outside the workspace (e.g. /tmp), register it first with " +
        "mcp__ukar-workspace__workspace_external-path-add, then retry."
      );
    },
  },
  {
    id: "file.block-md-direct-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (!path?.endsWith(".md")) return null;
      // Exceção por PATH, não extensão (CD-GUARDRAIL-NATIVE-TOOL-REDIRECT):
      // um .md fora da raiz do repo gerenciado (ex.: memória do Claude Code
      // em ~/.claude/projects/.../memory/) não tem equivalente MCP UKAR —
      // bloquear por extensão sozinha é falso-positivo confirmado em sessão.
      if (!isInsideManagedRepo(path)) return null;
      const isVaultDoc = path.includes("obsidian-vault/");
      return isVaultDoc
        ? "Use mcp__ukar-code__vault_read-section for vault documents"
        : "Use mcp__ukar-code__file_read-section for .md files, or mcp__ukar-data__rag_snippet for indexed files";
    },
  },
  {
    // CD-GUARDRAIL-NATIVE-RW-BLOCK (EP-GOVERNANCE-TOOL-REDIRECT phase 3): block
    // native Read of managed-repo files — use file_read-section (by section =
    // fewer tokens) or file_read. .md/.csv/.yaml/.env/ukar-logs have their own
    // policies above (excluded here to avoid double messages). Files OUTSIDE the
    // repo (/tmp, ~, scratch) are NOT blocked. /recovery-mode on suspends.
    id: "file.block-native-managed-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (!path || !isInsideManagedRepo(path)) return null;
      if (/\.(?:csv|ya?ml|env|md)$/i.test(path) || path.includes(".env.") || /\/(?:ukar|ukar)-[a-z0-9-]+\.log$/i.test(path)) return null;
      return "native Read of a repo file is blocked — use mcp__ukar-code__file_read-section (by section, token-efficient) or file_read. Emergency: /recovery-mode on.";
    },
  },
  {
    // Native Write/Edit/MultiEdit of a managed-repo file → UKAR edit tools.
    // Outside the repo (scratch, /tmp) is NOT blocked. /recovery-mode on suspends.
    id: "file.block-native-managed-write",
    evaluate({ toolName, args }) {
      if (toolName !== "Write" && toolName !== "Edit" && toolName !== "MultiEdit") return null;
      const path = getFilePath(args);
      if (!path || !isInsideManagedRepo(path)) return null;
      return path.includes("obsidian-vault/")
        ? `native ${toolName} on a vault doc is blocked — use mcp__ukar-code__vault_write-section / vault_create-document. Emergency: /recovery-mode on.`
        : `native ${toolName} of a repo file is blocked — use mcp__ukar-code__file_edit-lines / file_edit-symbol / file_write-section / file_create. Emergency: /recovery-mode on.`;
    },
  },
  {
    id: "file.block-bash-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      // `cat > doc.md` e `cat > doc.md <<EOF` são ESCRITA — a policy existe
      // para impedir LEITURA de arquivo gerenciado, não para barrar geração.
      if (/\b(?:cat|tee)\b[^|;&\n]*>/.test(cmd)) return null;
      const READ_FILE_RE =
        /(?:^|[;&]|&&|\|\|)\s*(?:sudo\s+)?(?:cat|head|tail|less|more|bat)\s+[^|;&\n]*?([^\s'"|;&]+\.(?:md|yaml|yml|toml|plist|gradle|xml|ts|tsx|js|mjs|cjs|py|cs|go|rs|java|kt|swift|rb|php))(?:['"\s]|$)/i;
      const readMatch = READ_FILE_RE.exec(cmd);
      // Mesma exceção por PATH do file.block-md-direct-read: se o arquivo
      // lido está fora da raiz do repo gerenciado, não há equivalente MCP a
      // redirecionar.
      if (readMatch && isInsideManagedRepo(readMatch[1]))
        return (
          "bash cat/head/tail on managed file types is blocked. " +
          "Use: mcp__ukar-code__file_read (direct read), " +
          "mcp__ukar-data__rag_snippet (semantic search), " +
          "mcp__ukar-code__vault_read-section (vault .md), " +
          "mcp__ukar-data__data-yaml-get (.yaml), " +
          "mcp__ukar-data__toml_get (.toml). " +
          "Emergency: /recovery-mode on to suspend this policy."
        );
      // CD-GUARDRAIL-UKAR-LOG-READ-REDIRECT: same utility list as above, but
      // deliberately NOT gated on isInsideManagedRepo — UKAR's own generated
      // logs (ukar-pty-*.log, ukar-analyze-*.log) always live outside the repo
      // (/tmp), by design. See file.block-ukar-log-read for the Read-tool twin.
      const UKAR_LOG_RE =
        /(?:^|[;&]|&&|\|\|)\s*(?:sudo\s+)?(?:cat|head|tail|less|more|bat)\s+[^|;&\n]*?([^\s'"|;&]*\/(?:ukar|ukar)-[a-z0-9-]+\.log)(?:['"\s]|$)/i;
      if (UKAR_LOG_RE.test(cmd))
        return (
          "bash cat/head/tail on an UKAR-generated log file is blocked. " +
          "Use mcp__ukar-code__file_read-section instead. If the path is outside " +
          "the workspace (e.g. /tmp), register it first with " +
          "mcp__ukar-workspace__workspace_external-path-add, then retry."
        );
      if (UKAR_RUN_LOG_BASH_RE.test(cmd))
        return "bash read of an UKAR runbook run log is blocked. " + UKAR_RUN_LOG_REDIRECT;
      return null;
    },
  },
  {
    // CD-GUARDRAIL-NATIVE-SEARCH-BLOCK (EP-GOVERNANCE-TOOL-REDIRECT phase 2):
    // native search tools have token-efficient MCP equivalents; block them so
    // agents stop spending context on raw sweeps. /recovery-mode on suspends.
    id: "search.block-native-grep-tool",
    evaluate({ toolName }) {
      if (toolName !== "Grep") return null;
      if (!getRepoToplevel()) return null; // only inside a git repo (UKAR workspace)
      return "native Grep is blocked — use mcp__ukar-code__domainmap_rag-search / mcp__ukar-code__domainmap_query / mcp__ukar-data__rag_search (indexed, token-efficient). Emergency: /recovery-mode on.";
    },
  },
  {
    id: "search.block-native-glob-tool",
    evaluate({ toolName }) {
      if (toolName !== "Glob") return null;
      if (!getRepoToplevel()) return null; // only inside a git repo (UKAR workspace)
      return "native Glob is blocked — use mcp__ukar-code__domainmap_query / mcp__ukar-code__file_search. Emergency: /recovery-mode on.";
    },
  },
  {
    // Block grep/rg/sed only when they operate on codebase content (a source
    // extension OR a repo source-dir token like internal/ src/ cmd/). find & awk
    // stay warn-only in guardrails.js (ops false-positives: logs/build/cache).
    // Pipelines with no codebase token (ps|grep, git log|grep, npm test|grep)
    // are NOT blocked. /recovery-mode on suspends.
    id: "search.block-codebase-bash-grep-sed",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      if (!getRepoToplevel()) return null; // only inside a git repo (UKAR workspace)
      // Scope per command segment: split on separators/pipes and only block a
      // segment that IS a grep/rg/sed invocation AND whose OWN args reference the
      // codebase. This avoids false positives where a codebase path lives in a
      // DIFFERENT segment of a compound command (e.g. `git add scripts/x.js &&
      // git status | grep '^M'` — the grep segment has no codebase token), and
      // where grep/sed appears only inside a string arg (git commit -m "...grep...",
      // git log --grep). `cat x.go | grep` stays caught by file.block-bash-read.
      for (const rawSeg of cmd.split(/[|;&\n]+/)) {
        const seg = rawSeg.trim().replace(/^sudo\s+/, "");
        if (!/^(?:grep|rg|sed)\b/.test(seg)) continue;
        const tok =
          /\b(?:internal|cmd|pkg|scripts|ukar-mcp|ukar-web|viewer|obsidian-vault)\//.test(seg) ||
          /(?:^|\s|\/)src\//.test(seg) ||
          /\.(?:go|ts|tsx|js|mjs|cjs|py|cs|rs|java|kt|swift|rb|php|md|ya?ml|toml|json)\b/.test(seg);
        if (tok)
          return "bash grep/rg/sed over codebase is blocked — use mcp__ukar-code__domainmap_rag-search / domainmap_query / mcp__ukar-data__rag_search for search, mcp__ukar-code__file_edit-lines / file_edit-symbol for edits. Emergency: /recovery-mode on.";
      }
      return null;
    },
  },
  {
    id: "shell.block-npm-publish",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = commandSkeleton(getCommand(args));
      if (cmd && /\bnpm\s+publish\b/.test(cmd))
        return "npm publish requires explicit user approval";
      return null;
    },
  },
  {
    id: "shell.block-force-push",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = commandSkeleton(getCommand(args));
      if (cmd && cmd.includes("git push") && (cmd.includes("--force") || / -[a-zA-Z]*f/.test(cmd)))
        return "Force push is forbidden by governance policy";
      return null;
    },
  },
  {
    id: "shell.block-ungated-release-push",
    evaluate({ toolName, args, cwd }) {
      if (toolName !== "Bash" || !cwd) return null;
      if (!existsSync(resolvePath(cwd, ".ukar/release-policy.yaml"))) return null;
      const cmd = commandSkeleton(getCommand(args));
      if (!cmd) return null;
      const segments = cmd.split(/\s*(?:&&|\|\||[;|\n])\s*/);
      for (const seg of segments) {
        if (!seg) continue;
        const isGitPush = /\bgit(?:\s+(?:-[A-Za-z](?:\s+\S+)?|--[A-Za-z-]+(?:=\S+)?))*\s+push\b/.test(seg);
        if (isGitPush && !/(?:^|\s)--dry-run(?:\s|$)/.test(seg)) {
          return "Direct git push is blocked when .ukar/release-policy.yaml is active. Use release.push in ukar-security.";
        }
        if (/\bgh\s+(?:pr\s+(?:create|merge)|release\s+create)\b/.test(seg)) {
          return "Direct gh PR/release command is blocked when .ukar/release-policy.yaml is active. Use github.pr-create or github.pr-merge in ukar-security.";
        }
      }
      return null;
    },
  },
  {
    id: "shell.block-direct-sqlite",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = commandSkeleton(getCommand(args));
      if (!cmd) return null;
      if (/(?:^|[;&|]\s{0,10})sqlite3\s/.test(cmd))
        return "Direct sqlite3 CLI is blocked. UKAR uses Postgres — use kanban/session/metrics MCP tools instead.";
      return null;
    },
  },
  {
    id: "security.block-env-dump",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const raw = getCommand(args);
      if (!raw) return null;
      // Esta policy tem padrões de DUAS naturezas, e a distinção importa:
      // `env`/`printenv` são o COMANDO invocado (avaliar o esqueleto, senão
      // uma citação em prosa bloqueia); já `node -e "…process.env…"` tem o
      // alvo DENTRO das aspas (avaliar o cru, senão o esqueleto apaga
      // justamente o que se quer detectar).
      const cmd = commandSkeleton(raw);
      // Duas condições, cada uma na visão certa: o programa tem de ser
      // INVOCADO (posição de comando no esqueleto) E o conteúdo suspeito tem
      // de existir no comando CRU (fica dentro das aspas). Só a primeira
      // libera `node -e "…process.env…"`; só a segunda bloqueia a frase
      // "node lia process.env direto" numa mensagem de commit.
      const INVOKES = (re) => re.test(cmd);
      const CONTENT_RULES = [
        [/(?:^|[;&|(]\s*|\$\(\s*)(?:node|bun|deno)\b/, /process\.env\b(?!\.\w)/],
        [/(?:^|[;&|(]\s*|\$\(\s*)python3?\b/, /os\.\w*environ/],
        [/(?:^|[;&|(]\s*|\$\(\s*)(?:echo|printf)\b/, /\$\{?\w*(KEY|SECRET|TOKEN|PASSWORD|CREDENTIAL|AUTH)/i],
        [/(?:^|[;&|(]\s*|\$\(\s*)cat\b/, /\/proc\/self\/environ/],
      ];
      for (const [invoked, content] of CONTENT_RULES) {
        if (INVOKES(invoked) && content.test(raw))
          return "Blocked: command would expose environment variables containing secrets";
      }
      const ENV_PATTERNS = [
        /(?:^|[;&|]\s*)env\b(?!\s+[\w-]+=)/,
        /\bprintenv\b/, /\bexport\s+-p\b/, /\bdeclare\s+-x\b/, /\bcompgen\s+-e\b/,
      ];
      for (const pattern of ENV_PATTERNS) {
        if (pattern.test(cmd))
          return "Blocked: command would expose environment variables containing secrets";
      }
      return null;
    },
  },
  {
    id: "security.block-shell-env-file",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const PATTERNS = [
        /\b(?:cat|less|more|head|tail|strings|xxd|od|bat)\b.*\.env\b/,
        /\b(?:grep|rg|ag|ack)\b.*\.env\b/,
        /\bsource\b.*\.env\b/,
        /(?:^|[\s;&|])\.\s+.*\.env\b/,
      ];
      for (const p of PATTERNS) {
        if (p.test(cmd))
          return "Blocked: command would read .env file contents that may contain secrets";
      }
      return null;
    },
  },
  {
    id: "security.block-sensitive-file-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (!path) return null;
      for (const pattern of SENSITIVE_FILE_PATTERNS) {
        if (pattern.test(path))
          return "Blocked: file may contain private keys or credentials — do not send to AI providers";
      }
      return null;
    },
  },
  {
    id: "security.block-shell-sensitive-file",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const raw = getCommand(args);
      if (!raw) return null;
      // Apaga só o CORPO de heredocs, preservando aspas (ao contrário de
      // commandSkeleton default): corrige o falso-positivo real confirmado
      // em sessão — `git commit -m "$(cat <<'EOF' ... packaging/.npmrc ...
      // EOF)"` só MENCIONA ".npmrc" em prosa dentro do heredoc (a mensagem
      // de commit), mas virava um token batendo em /\.npmrc$/ e bloqueava um
      // commit que não lê arquivo nenhum. `cat "~/.ssh/id_rsa"` (aspas, sem
      // heredoc) continua intacto e bloqueando — é exatamente o argumento
      // real que esta policy existe para pegar.
      const cmd = commandSkeleton(raw, { blankQuotes: false });
      if (!/\b(?:cat|less|more|head|tail|strings|xxd|od|bat|base64)\b/.test(cmd)) return null;
      // Testa cada TOKEN do comando, não só a string inteira: padrões
      // ancorados em fim (\.pem$, credentials\.\w+$) falhavam quando o
      // caminho vinha entre aspas — bastava citar o arquivo para escapar.
      const tokens = cmd.split(/[\s"'|;&()]+/).filter(Boolean);
      for (const pattern of SENSITIVE_FILE_PATTERNS) {
        if (pattern.test(cmd) || tokens.some((t) => pattern.test(t)))
          return "Blocked: command would read a file containing private keys or credentials";
      }
      return null;
    },
  },
  {
    id: "security.block-az-token-expose",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = commandSkeleton(getCommand(args));
      if (!cmd) return null;
      if (/^\s*(?:python3?|node|ruby|perl)\b/.test(cmd)) return null;
      if (!/az\s+account\s+get-access-token/.test(cmd)) return null;
      if (/\|\s*jq\b/.test(cmd) || />\s*\/dev\/null/.test(cmd)) return null;
      return (
        "Blocked: az account get-access-token outputs a plain-text token. " +
        "Pipe to jq (e.g. | jq -r .accessToken) to extract only the needed field."
      );
    },
  },
  {
    // CD-DEPLOY-PASS-SECRETS-VAULT: o agente AUTORA caminhos do cofre; quem
    // lê VALOR é o humano, na máquina dele, com o gpg-agent dele. Bloqueia em
    // qualquer ferramenta de shell (Bash e as MCP) — cobrir só Bash deixaria a
    // porta dos fundos aberta. `pass ls|find|git` seguem livres: path não é
    // segredo, e é deles que o catálogo é montado.
    id: "security.block-vault-value-read",
    evaluate({ toolName, args }) {
      if (!SHELL_TOOLS.has(toolName)) return null;
      const cmd = commandSkeleton(getShellText(args));
      if (!cmd) return null;
      // Todo padrão é ancorado em POSIÇÃO DE COMANDO (início, após pipe/;/&&
      // ou dentro de $()). Sem a âncora, uma menção em prosa — mensagem de
      // commit, doc, grep pelo termo — viraria bloqueio (falso positivo real,
      // pego ao commitar este próprio card).
      const AT_CMD = "(?:^|[;&|(]\\s*|\\$\\(\\s*)";
      const VALUE_READ = [
        new RegExp(AT_CMD + "pass\\s+(?:show|insert|edit|generate|cp|mv|rm)\\b"),
        new RegExp(AT_CMD + "pass\\s+-c\\b"),
        new RegExp(AT_CMD + "gpg2?\\s+[^|;&]*--(?:decrypt|export-secret-keys|export-secret-subkeys)\\b"),
        new RegExp(AT_CMD + "gpg2?\\s+-[a-zA-Z]*d[a-zA-Z]*\\b"),
      ];
      for (const p of VALUE_READ) {
        if (p.test(cmd)) {
          return (
            "Blocked: leitura de VALOR do cofre (pass/gpg) é do humano, nunca do agente. " +
            "O agente declara o PATH (pass ls/find são permitidos) e gera o runbook; " +
            "a execução do seed/rotação é human-gated via ukar-cli."
          );
        }
      }
      return null;
    },
  },
  {
    id: "kanban.require-active-cardtask",
    evaluate({ toolName, args, cwd }) {
      const CODE_RE = /\.(?:go|ts|tsx|js|mjs|cjs|py|cs|java|kt|rs|rb|php|swift)$/i;

      let path = null;
      if (MUTATION_TOOLS.has(toolName)) {
        path = getFilePath(args);
        if (!path || !CODE_RE.test(path)) return null;
      } else if (SHELL_TOOLS.has(toolName)) {
        // CD-GUARDRAIL-BASH-FILE-MUTATION-GAP: Write/Edit aren't the only way
        // to mutate a code file — Bash/python3/sed/tee/redirection do the
        // same thing while bypassing this gate entirely. Detection is
        // best-effort and fail-open (see findShellCodeFileWrite); an
        // ambiguous command is simply not flagged here, same posture as the
        // rest of this file.
        path = findShellCodeFileWrite(getShellText(args), CODE_RE);
        if (!path) return null;
      } else {
        return null;
      }

      const workspaceFilter = resolveWorkspaceSync(cwd);

      const doingCards = fetchDoingCardsSync(workspaceFilter);
      if (doingCards === null) return null; // fail-open: ukar-core unreachable

      for (const card of doingCards) {
        try {
          const raw = execFileSync("curl", [
            "-sf", "-X", "POST", `${UKAR_BASE}/tools/cardtask.list`,
            "-H", CT_JSON,
            "-H", `X-Ukar-Workspace: ${workspaceFilter}`,
            "-d", JSON.stringify({ card_id: card.id }),
          ], { stdio: "pipe", encoding: "utf8", timeout: 3000 });
          const tasks = JSON.parse(raw) ?? [];
          if (Array.isArray(tasks) && tasks.some((t) => t.status === "doing")) return null;
        } catch { continue; }
      }


      const cardIds = doingCards.map((c) => c.id).join(", ") || "(nenhum card em doing)";
      return (
        `Nenhum cardtask em doing encontrado para os cards: ${cardIds}.\n` +
        `Crie cardtasks antes de escrever código:\n` +
        `  mcp__ukar-kanban__cardtask_decompose card_id="CD-XXX"\n` +
        `  mcp__ukar-kanban__cardtask_move id="CD-XXX-T01" to="doing"`
      );
    },
  },
  {
    id: "loc.block-over-limit",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd || !/\bgit\s+commit\b/.test(cmd)) return null;

      const EXCLUDED = ["/vendor/", "/dist/", "/node_modules/", "/.gen/"];
      const LOC_EXTS = /\.(go|ts|tsx)$/;
      const LOC_LIMIT = 550;

      let staged;
      try {
        staged = execFileSync("git", ["diff", "--cached", "--name-only"], { stdio: "pipe", encoding: "utf8", timeout: 3000 })
          .trim().split("\n").filter(Boolean);
      } catch { return null; }


      const over = [];
      for (const file of staged) {
        if (!LOC_EXTS.test(file)) continue;
        if (EXCLUDED.some((ex) => ("/" + file).includes(ex))) continue;
        try {
          const lines = readFileSync(file, "utf8").split("\n").length;
          if (lines > LOC_LIMIT) over.push(`  ${file}  (${lines} LOC — limit ${LOC_LIMIT})`);
        } catch { continue; }
      }

      if (over.length > 0)
        return `LOC limit exceeded — commit blocked. Decompose before committing:\n${over.join("\n")}`;
      return null;
    },
  },
  {
    id: "git.block-protected-branch",
    evaluate({ toolName, args }) {
      if (!MUTATION_TOOLS.has(toolName)) {
        if (toolName !== "Bash") return null;
        const cmd = getCommand(args);
        if (!cmd || !/\bgit\s+commit\b/.test(cmd)) return null;
      }
      const branch = getCurrentBranch();
      if (!branch || !PROTECTED_BRANCHES.has(branch)) return null;
      return (
        `Direct modifications to "${branch}" branch are prohibited. ` +
        `Create a feature branch first: git checkout -b feature/CD-XXX-description\n` +
        `Emergency bypass: /recovery-mode on`
      );
    },
  },
  {
    // CD-WSBND-01: prevent native Write/Edit/Bash mutations targeting unrelated
    // Git repositories or GitHub repos outside the session workspace group.
    id: "workspace.block-cross-repo-mutation",
    evaluate({ toolName, args, cwd }) {
      return checkWorkspaceBoundary({ toolName, args, cwd: cwd || process.cwd() });
    },
  },
  {
    // CD-GUARDRAIL-SHELL-CODE-WRITE-BLOCK: the write-side twin of
    // file.block-native-managed-write. Agents bypass the UKAR edit tools by
    // writing a managed file through a shell interpreter (python open(...,'w'),
    // sed -i, perl/ruby -i, tee, > redirect). findShellCodeFileWrite resolves
    // the target (vars + heredoc aware); if it is a managed repo file, redirect
    // to the typed UKAR tool. Only INSIDE the repo — scratch/tmp/build codegen is
    // untouched (same posture as the other managed-path policies).
    // /recovery-mode on suspends.
    id: "exec.block-shell-code-file-write",
    evaluate({ toolName, args }) {
      if (!SHELL_TOOLS.has(toolName)) return null;
      const path = findShellCodeFileWrite(getShellText(args), SHELL_WRITE_MANAGED_RE, { interpreterOnly: true });
      if (!path || !isInsideManagedRepo(path)) return null;
      return shellWriteRedirectMessage(path);
    },
  },
  {
    // CD-SHUNT-NATIVE-01: block unbounded reads > UKAR_SHUNT_MIN_LINES (default 350)
    // and redirect to doc_summarize, file_read-section, domainmap_rag-search, or ranged file_read.
    // Avoids double messages with repo-managed Read/Bash policies when isInsideManagedRepo(path).
    id: "file.block-large-unbounded-read",
    evaluate({ toolName, args, cwd }) {
      const cfg = resolveShuntConfig();
      if (cfg.mode !== "block") return null;
      const hit = evaluateShuntRead({ toolName, args, cwd });
      if (!hit) return null;
      if ((toolName === "Read" || toolName === "Bash") && isInsideManagedRepo(hit.path)) {
        return null;
      }
      return hit.message;
    },
  },
];

// ── Public API ────────────────────────────────────────────────────────────────

/**
 * evaluatePolicy(event) — run all policies against a normalized event.
 * Returns an array of {id, message} for each violation (empty = allow).
 *
 * @param {object} event
 * @param {'claude-code'|'opencode'} event.client
 * @param {string} event.toolName  — semantic: Write|Edit|Read|Bash or raw name
 * @param {object} event.args      — { file_path?, command?, ... }
 * @param {string} [event.cwd]     — current working directory
 */
export function evaluatePolicy(event) {
  const violations = [];
  for (const policy of POLICIES) {
    try {
      const msg = policy.evaluate(event);
      if (msg) violations.push({ id: policy.id, message: annotateToolNames(msg) });
    } catch { /* non-fatal — skip failing policy */ }
  }
  for (const v of violations) logViolationToKB(event, v);
  return violations;
}


// ── WARN tier (EP-GOVERNANCE-TOOL-REDIRECT) ─────────────────────────────────────
// Non-blocking efficiency nudges, shared by both clients so they live in ONE
// place. Entirely additive: the blocking POLICIES/evaluatePolicy above are
// untouched. evaluateWarnings never throws, never logs a violation, never
// affects exit/throw — advisories only. Each adapter emits them to its own
// stderr/console after doing the (unchanged) blocking eval.
const WARN_SOURCE_SKIP_RE = /\.(md|csv|ya?ml|json|toml|xml|env|txt|log)$/i;
// Matches the UKAR file_read MCP tool across clients (mcp__ukar-code__file_read,
// opencode's raw name, bare file_read) but NOT file_read-section.
const WARN_FILE_READ_TOOL_RE = /(?:^|[._-])file[_-]?read$/i;

export const WARN_POLICIES = [
  {
    // Whole-file source read with no bounding range — search first, read the slice.
    id: "search.warn-whole-file-read",
    evaluate({ toolName, args, cwd }) {
      const cfg = resolveShuntConfig();
      const shuntHit = evaluateShuntRead({ toolName, args, cwd });
      if (shuntHit) {
        if (cfg.mode === "block") return null; // blocked by file.block-large-unbounded-read
        if (cfg.mode === "warn") return shuntHit.message;
      }
      if (!WARN_FILE_READ_TOOL_RE.test(toolName || "")) return null;
      if (args?.offset != null || args?.limit != null) return null;
      const path = (typeof args?.path === "string" ? args.path : getFilePath(args));
      if (!path || WARN_SOURCE_SKIP_RE.test(path)) return null;
      return "file_read de arquivo-fonte inteiro — busque primeiro (mcp__ukar-code__domainmap_rag-search / domainmap_query / domainmap_where-is → file:line), use mcp__ukar-code__doc_summarize para triagem, ou leia a faixa com file_read-section.";
    },
  },
  {
    // Native find/awk as code search — prefer the domain map / RAG.
    id: "search.warn-native-find-awk",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args) || "";
      if (/(?:^|[|;&]|&&|\|\|)\s*(?:find|awk)\b/.test(cmd))
        return "bash find/awk — se for busca no codebase, prefira mcp__ukar-code__domainmap_query / file_search / mcp__ukar-data__rag_search.";
      return null;
    },
  },
  {
    // Polling an UKAR async/pty job's raw log with grep/tail/until/sleep instead
    // of the async job API — system_bash-status knows done/failed/exit_code.
    id: "exec.warn-ukar-log-poll",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args) || "";
      if (/\/(?:ukar|ukar)-[a-z0-9-]+\.log\b/i.test(cmd) && /\b(grep|tail|cat|until|while|sleep)\b/.test(cmd))
        return "polling de log de job async do UKAR — use mcp__ukar-system__system_bash-status (done|failed|exit_code) + system_bash-output; para ler o log use file_read-section. Não faça grep/sleep no .log cru.";
      return null;
    },
  },
  {
    // CD-GUARDRAIL-SHELL-CODE-WRITE-BLOCK Caso 2: um PROGRAMA inline substancial
    // de operação via interpretador (heredoc multi-linha python/node/perl/ruby,
    // ou -c/-e multi-statement) é código de suporte efêmero que deveria ser um
    // UKAR runbook (repetível/versionado) ou system_bash (one-off). Advisory, nunca
    // bloqueia. Não dispara em one-liner trivial; pula o caso de escrita de
    // arquivo gerenciado (esse já é BLOCK com redirect próprio).
    id: "exec.warn-inline-program-use-runbook",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      if (!getRepoToplevel()) return null;
      const cmd = getCommand(args) || "";
      if (findShellCodeFileWrite(cmd, SHELL_WRITE_MANAGED_RE, { interpreterOnly: true })) return null; // write → BLOCK path
      if (!/(?:^|[;&|(]\s*|\$\(\s*)(?:python3?|node|perl|ruby)\b/.test(cmd)) return null;
      const hasInterpHeredoc = /(?:python3?|node|perl|ruby)\b[^\n]*<<-?\s*['"]?[A-Za-z_]\w*/.test(cmd);
      const heredocMulti = hasInterpHeredoc && cmd.split("\n").length >= 4;
      const inlineMulti = /\s-[ce]\b/.test(cmd) && /(?:;[^\n]*;|\n)/.test(cmd);
      if (heredocMulti || inlineMulti)
        return "programa inline de ops via interpretador — se for operação repetível, registre/reuse um UKAR runbook (mcp__ukar-system__runbook_register / runbook_list) em vez de heredoc efêmero; para one-off use mcp__ukar-system__system_bash.";
      return null;
    },
  },
];

/**
 * Non-blocking efficiency advisories. Same event shape as evaluatePolicy.
 * Returns [{id, message}] — callers print them, never block. Never throws.
 */
export function evaluateWarnings(event) {
  const warnings = [];
  for (const policy of WARN_POLICIES) {
    try {
      const msg = policy.evaluate(event);
      if (msg) warnings.push({ id: policy.id, message: annotateToolNames(msg) });
    } catch { /* non-fatal — a missed nudge is harmless */ }
  }
  return warnings;
}
