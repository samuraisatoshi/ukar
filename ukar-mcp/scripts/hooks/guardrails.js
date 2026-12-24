/**
 * UKAR Guardrails — PreToolUse hook
 *
 * Reads hook payload from stdin ({tool_name, tool_input, ...}),
 * evaluates governance policies, and exits:
 *   0 → allow (no output)
 *   2 → block (prints GOVERNANCE VIOLATION message to stdout)
 *
 * Tool names in Claude Code are PascalCase: Read, Bash, Write, Edit, Glob, Grep.
 * Invoked by Claude Code as a PreToolUse hook via .claude/settings.json.
 *
 * Policies:
 *   file.block-csv-read            — Read on .csv files
 *   file.block-yaml-read           — Read on .yaml/.yml files
 *   file.block-env-read            — Read on .env files
 *   file.block-md-direct-read      — Read on .md files
 *   file.block-bash-read           — Bash cat/head/tail on managed extensions
 *   shell.block-npm-publish        — Bash npm publish
 *   shell.block-force-push         — Bash git push --force
 *   shell.block-direct-postgres    — Bash psql direct / UKAR DB files
 *   shell.block-grep-codebase      — Bash grep -r/-n on source dirs → file_search/domainmap
 *   shell.block-find-source        — Bash find -name "*.go|ts|..." → file_search/file_info
 *   shell.block-curl-ukar-core      — Bash curl localhost:6583 → MCP tools
 *   shell.warn-bash-for-analysis   — Bash grep|awk/sed pipelines on code → PTY+bash-analyze
 *   security.block-env-dump        — Bash env/printenv/export -p
 *   security.block-shell-env-file  — Bash cat/grep on .env files
 *   security.block-sensitive-file-read   — Read on credential files
 *   security.block-shell-sensitive-file  — Bash cat on credential files
 *   security.block-az-token-expose       — az account get-access-token without jq
 *   git.block-protected-branch     — Write/Edit/git commit on main/staging/master
 */

import { readFileSync } from "node:fs";
import { execSync } from "node:child_process";

// ── Branch detection ──────────────────────────────────────────────────────────

let _cachedBranch = undefined;
function getCurrentBranch() {
  if (_cachedBranch !== undefined) return _cachedBranch;
  try {
    _cachedBranch = execSync("git rev-parse --abbrev-ref HEAD", {
      stdio: "pipe",
      encoding: "utf8",
      timeout: 2000,
    }).trim();
  } catch {
    _cachedBranch = null;
  }
  return _cachedBranch;
}

const PROTECTED_BRANCHES = new Set(["main", "master", "staging"]);
const MUTATION_TOOLS = new Set(["Write", "Edit"]);

// ── Helpers ───────────────────────────────────────────────────────────────────

function getFilePath(args) {
  return typeof args?.file_path === "string" ? args.file_path : null;
}

function getCommand(args) {
  return typeof args?.command === "string" ? args.command : null;
}

// ── Sensitive file patterns ───────────────────────────────────────────────────

const SENSITIVE_FILE_PATTERNS = [
  /\.pem$/,
  /\.key$/,
  /\.p12$/,
  /\.pfx$/,
  /\.jks$/,
  /\.keystore$/,
  /\bid_rsa\b/,
  /\bid_ecdsa\b/,
  /\bid_ed25519\b/,
  /\bcredentials\.\w+$/,
  /\bsecrets\.\w+$/,
  /\bservice[-_]?account.*\.json$/,
  /\.kube\/config$/,
  /\.docker\/config\.json$/,
  /\.aws\/credentials$/,
  /\.npmrc$/,
  /\.pypirc$/,
  /\.netrc$/,
];

// ── Policies ──────────────────────────────────────────────────────────────────

const POLICIES = [
  // file.block-csv-read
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

  // file.block-yaml-read
  {
    id: "file.block-yaml-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path && (path.endsWith(".yaml") || path.endsWith(".yml")))
        return (
          "Use mcp__ukar-data__data-yaml-get instead of reading YAML files directly. " +
          "Example: data-yaml-get file=\"config/ukar.yaml\" path=\"section.key\""
        );
      return null;
    },
  },

  // file.block-env-read
  {
    id: "file.block-env-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (path && (path.endsWith(".env") || path.includes(".env.")))
        return "Never read .env files directly — they may contain secrets. Use OS Keychain via mcp__ukar-infra__credential_status.";
      return null;
    },
  },

  // file.block-md-direct-read
  {
    id: "file.block-md-direct-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (!path?.endsWith(".md")) return null;
      const isVaultDoc = path.includes("obsidian-vault/");
      return isVaultDoc
        ? "Use mcp__ukar-code__vault_read-section for vault documents — direct Read bypasses structured access"
        : 'Use mcp__ukar-code__file_read-section path="<path>" heading="<heading>" for .md files, or mcp__ukar-data__rag_snippet for indexed files';
    },
  },

  // file.block-bash-read — cat/head/tail on managed extensions
  {
    id: "file.block-bash-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const READ_RE = /(?:^|[;&|\s])(?:cat|head|tail|less|more|bat)\s/;
      const MANAGED_RE =
        /\.(?:md|yaml|yml|toml|plist|gradle|xml|ts|tsx|js|mjs|cjs|py|cs|go|rs|java|kt|swift|rb|php)(?:['"\s]|$)/i;
      if (READ_RE.test(cmd) && MANAGED_RE.test(cmd))
        return (
          "Bash cat/head/tail on managed file types is blocked. " +
          "Use: mcp__ukar-data__rag_snippet (semantic), mcp__ukar-code__file_read (direct with offset/limit), " +
          "mcp__ukar-code__vault_read-section (.md vault), mcp__ukar-data__data-yaml-get (.yaml), " +
          "mcp__ukar-data__toml_get (.toml). Emergency: /recovery-mode to suspend this policy."
        );
      return null;
    },
  },

  // shell.block-npm-publish
  {
    id: "shell.block-npm-publish",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (cmd && /\bnpm\s+publish\b/.test(cmd))
        return "npm publish is blocked: requires explicit user approval. Ask the user before running npm publish.";
      return null;
    },
  },

  // shell.block-force-push
  {
    id: "shell.block-force-push",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (
        cmd &&
        cmd.includes("git push") &&
        (cmd.includes("--force") || / -[a-zA-Z]*f/.test(cmd))
      )
        return "Force push is forbidden by governance policy. Use a PR via mcp__ukar-infra__ado_pr-create instead.";
      return null;
    },
  },

  // shell.block-direct-postgres
  {
    id: "shell.block-direct-postgres",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      if (/(?:^|[;&|]\s{0,10})psql\s/.test(cmd))
        return "Direct psql CLI access is blocked. Use kanban/deploy/rag MCP tools instead.";
      if (/(?:\.ukar[/\\][^\s"']*\.db|\bukar\.db\b)/.test(cmd))
        return "Direct access to UKAR database files is blocked. Use kanban/session/metrics MCP tools.";
      return null;
    },
  },

  // security.block-env-dump
  {
    id: "security.block-env-dump",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const ENV_PATTERNS = [
        /(?:^|[;&|]\s*)env\b(?!\s+[\w-]+=)/,
        /\bprintenv\b/,
        /\bexport\s+-p\b/,
        /\bdeclare\s+-x\b/,
        /\bcompgen\s+-e\b/,
        /\becho\b.*\$\{?\w*(KEY|SECRET|TOKEN|PASSWORD|CREDENTIAL|AUTH)/i,
        /\bprintf\b.*\$\{?\w*(KEY|SECRET|TOKEN|PASSWORD|CREDENTIAL|AUTH)/i,
        /\bcat\b.*\/proc\/self\/environ/,
        /\bnode\b.*process\.env\b(?!\.\w)/,
        /\bpython\b.*os\.\w*environ/,
      ];
      for (const pattern of ENV_PATTERNS) {
        if (pattern.test(cmd))
          return (
            "Blocked: command would expose environment variables that may contain secrets. " +
            "Credentials must be stored in OS Keychain — use mcp__ukar-infra__credential_status to verify."
          );
      }
      return null;
    },
  },

  // security.block-shell-env-file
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
          return "Blocked: command would read .env file contents. Never read .env files via shell — use OS Keychain.";
      }
      return null;
    },
  },

  // security.block-sensitive-file-read
  {
    id: "security.block-sensitive-file-read",
    evaluate({ toolName, args }) {
      if (toolName !== "Read") return null;
      const path = getFilePath(args);
      if (!path) return null;
      for (const pattern of SENSITIVE_FILE_PATTERNS) {
        if (pattern.test(path))
          return "Blocked: file may contain private keys or credentials. Reading this file would send sensitive data to the AI provider.";
      }
      return null;
    },
  },

  // security.block-shell-sensitive-file
  {
    id: "security.block-shell-sensitive-file",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      if (!/\b(?:cat|less|more|head|tail|strings|xxd|od|bat|base64)\b/.test(cmd))
        return null;
      for (const pattern of SENSITIVE_FILE_PATTERNS) {
        if (pattern.test(cmd))
          return "Blocked: command would read a file containing private keys or credentials.";
      }
      return null;
    },
  },

  // security.block-az-token-expose
  {
    id: "security.block-az-token-expose",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      if (/^\s*(?:python3?|node|ruby|perl)\b/.test(cmd)) return null;
      if (!/az\s+account\s+get-access-token/.test(cmd)) return null;
      if (/\|\s*jq\b/.test(cmd) || />\s*\/dev\/null/.test(cmd)) return null;
      return (
        "Blocked: az account get-access-token outputs an access token in plain text. " +
        "Pipe to jq (e.g. | jq -r .accessToken) to extract only the needed field."
      );
    },
  },

  // git.block-protected-branch
  {
    id: "git.block-protected-branch",
    evaluate({ toolName, args }) {
      if (!MUTATION_TOOLS.has(toolName)) {
        if (toolName !== "Bash") return null;
        const cmd = getCommand(args);
        if (!cmd) return null;
        if (!/\bgit\s+commit\b/.test(cmd)) return null;
      }
      const branch = getCurrentBranch();
      if (branch === null || branch === undefined) return null;
      if (!PROTECTED_BRANCHES.has(branch)) return null;
      return (
        `Direct modifications to "${branch}" branch are prohibited. ` +
        `Create a feature branch first:\n` +
        `  git checkout -b feature/CD-XXX-description\n` +
        `Standard flow: feature/CD-XXX → dev → PR staging → main\n` +
        `Emergency bypass: /recovery-mode on`
      );
    },
  },

  // shell.block-grep-codebase
  {
    id: "shell.block-grep-codebase",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const GREP_RECURSIVE = /(?:^|[;&|\s])grep\s+(?:\S+\s+)*-[a-zA-Z]*[rR][a-zA-Z]*/;
      const GREP_ON_SRC_FILE = /(?:^|[;&|\s])grep\s+(?:\S+\s+)*-[a-zA-Z]*n[a-zA-Z]*\s+.*\.(go|ts|tsx|js|mjs|cjs|py|rs|java|kt|cs|rb)\b/;
      const SOURCE_PATH = /(?:src|internal|cmd|pkg|lib|domain|infra|ukar-mcp\/src|ukar-core)\//;
      if ((GREP_RECURSIVE.test(cmd) && SOURCE_PATH.test(cmd)) || GREP_ON_SRC_FILE.test(cmd))
        return (
          "Bash grep on source code is blocked. Use UKAR MCP tools:\n" +
          "  • Symbol/entity → mcp__ukar-code__domainmap_where-is or mcp__ukar-code__domainmap_query\n" +
          "  • Pattern match → mcp__ukar-code__file_search path=\"<dir>\" pattern=\"<regex>\"\n" +
          "  • Semantic      → mcp__ukar-data__rag_search or mcp__ukar-data__rag_snippet\n" +
          "Emergency bypass: /recovery-mode on"
        );
      return null;
    },
  },

  // shell.block-find-source
  {
    id: "shell.block-find-source",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const FIND_SRC = /(?:^|[;&|\s])find\s(?:[^|&;]*?)-name\s+["']?\*\.(go|ts|tsx|js|mjs|cjs|py|rs|java|kt|cs|rb|php)["']?/;
      if (FIND_SRC.test(cmd))
        return (
          "Bash find on source files is blocked. Use UKAR MCP tools:\n" +
          "  • File by pattern → mcp__ukar-code__file_search path=\"<dir>\" pattern=\"<regex>\"\n" +
          "  • Directory list  → mcp__ukar-code__file_info path=\"<dir>\"\n" +
          "Emergency bypass: /recovery-mode on"
        );
      return null;
    },
  },

  // shell.block-curl-ukar-core
  {
    id: "shell.block-curl-ukar-core",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      if (/\bcurl\b.*(?:localhost|127\.0\.0\.1):6583\b/.test(cmd))
        return (
          "Direct curl to UKAR core (port 6583) is blocked. Use the corresponding MCP tool:\n" +
          "  • Kanban ops → mcp__ukar-kanban__kanban_*\n" +
          "  • Code/RAG   → mcp__ukar-code__* or mcp__ukar-data__*\n" +
          "  • Infra      → mcp__ukar-infra__*\n" +
          "Emergency bypass: /recovery-mode on"
        );
      return null;
    },
  },

  // shell.warn-bash-for-analysis
  {
    id: "shell.warn-bash-for-analysis",
    evaluate({ toolName, args }) {
      if (toolName !== "Bash") return null;
      const cmd = getCommand(args);
      if (!cmd) return null;
      const ANALYSIS_PIPE = /\bgrep\b[^|]*\|[^|]*\b(?:awk|sed|sort\s+-[a-z]*u|uniq|wc\s+-[lw]|xargs\s+grep)\b/;
      const CODE_CONTEXT = /\.(go|ts|tsx|js|py|rs)\b|(?:src\/|internal\/|ukar-)/;
      if (ANALYSIS_PIPE.test(cmd) && CODE_CONTEXT.test(cmd))
        return (
          "Complex shell analysis pipeline on source code is blocked. " +
          "Use PTY session + bash-analyze (Ollama) instead:\n" +
          "  1. mcp__ukar-kanban__pty_session-start  command=\"bash\"\n" +
          "  2. mcp__ukar-kanban__pty_session-write  session_id=\"...\" data=\"<cmd>\\n\"\n" +
          "  3. mcp__ukar-kanban__pty_session-read   session_id=\"...\"\n" +
          "  4. mcp__ukar-kanban__bash-analyze       to interpret output via Ollama\n" +
          "Emergency bypass: /recovery-mode on"
        );
      return null;
    },
  },
];

// ── Main ──────────────────────────────────────────────────────────────────────

function main() {
  let payload;
  try {
    const raw = readFileSync("/dev/stdin", "utf8");
    payload = JSON.parse(raw);
  } catch {
    process.exit(0);
  }

  const toolName = typeof payload?.tool_name === "string" ? payload.tool_name : "";
  const args = payload?.tool_input ?? {};

  const violations = [];
  for (const policy of POLICIES) {
    try {
      const msg = policy.evaluate({ toolName, args });
      if (msg) violations.push(`[${policy.id}] ${msg}`);
    } catch {
      // fail-open on policy error
    }
  }

  if (violations.length > 0) {
    process.stdout.write(`GOVERNANCE VIOLATION:\n${violations.join("\n")}\n`);
    process.exit(2);
  }

  process.exit(0);
}

main();
