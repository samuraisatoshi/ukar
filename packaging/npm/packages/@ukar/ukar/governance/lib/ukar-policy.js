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

import { readFileSync, realpathSync } from "node:fs";
import { resolve as resolvePath, dirname, basename, sep as PATH_SEP } from "node:path";
import { homedir } from "node:os";
import { execSync, execFileSync } from "node:child_process";
import { resolveWorkspaceSync } from "./ukar-workspace-resolver.js";
import {
  SHELL_TOOLS, getShellText, commandSkeleton, findShellCodeFileWrite,
  SENSITIVE_FILE_PATTERNS,
} from "./ukar-policy-shell.js";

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
      if (msg) violations.push({ id: policy.id, message: msg });
    } catch { /* non-fatal — skip failing policy */ }
  }
  for (const v of violations) logViolationToKB(event, v);
  return violations;
}
