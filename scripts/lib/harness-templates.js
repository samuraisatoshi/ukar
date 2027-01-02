// harness-templates.js — Canonical build-time templates for multi-harness
// distribution (CD-SWARM-11).
//
// INVARIANT: Generated templates never emit UKAR_WORKSPACE_ID or paid API keys.

export const DEFAULT_MAGNITUDE_OPENAI_URL = "http://127.0.0.1:10100/inference/v1";
export const DEFAULT_MAGNITUDE_ANTHROPIC_URL = "http://127.0.0.1:10100/inference/anthropic";
export const DEFAULT_OLLAMA_URL = "http://127.0.0.1:11434";

/** Canonical UKAR worker persona markdown for Grok Build. */
export function buildGrokPersona() {
  return [
    "<!-- UKAR-MANAGED-PERSONA v1 -->",
    "# UKAR Governed Worker",
    "",
    "Follow these rules in every session:",
    "- Run `kanban_next-step` before you change a file.",
    "- Change no file unless a card is in `doing`.",
    "- Pass `workspace_id` explicitly when the tool runs outside a workspace folder.",
    "- Stay inside the assigned worktree and cardtask. Spawn no unauthorized subagents.",
    "- Label evidence as `measured`, `inferred`, or `guess`.",
    "- Read `ukar://worker-contract`; execute reversible work in scope without asking, stop only for irreversible actions.",
    "- Write docs, prompts, and error messages in ASD-STE100 English.",
    "- Use release.push, github.pr-create, and github.pr-merge when .ukar/release-policy.yaml is present.",
    "- Run `context.compact-resume` after compaction and log failed approaches with `context.failed-attempt-record`.",
    "- Think -> plan -> validate hypotheses before coding. Use Spock (`formal-spec_*`) to check algorithms, FSMs, and concurrency before implementation.",
    "- Load `workspace_kb-session-load` and `workspace_tip-session-load` at session start; search `workspace_kb-search`/`workspace_tip-search` before non-trivial work and save verified lessons.",
    "- Read `ukar://playbooks/{type}` and `ukar://principles/{id}` on demand.",
    "",
  ].join("\n");
}

/** POSIX pre-tool governance hook for Grok Build without any global workspace pin. */
export function buildGrokPreToolHook() {
  return [
    "#!/bin/sh",
    "# UKAR-MANAGED-HOOK v1",
    "# Remind governed Grok Build workers to obey the doing-card and shunt gates.",
    "set -eu",
    'TOOL_NAME="${GROK_TOOL_NAME:-}"',
    'case "$TOOL_NAME" in',
    "  *read*|*cat*)",
    '    if [ "${UKAR_RECOVERY_MODE:-0}" != "1" ] && [ "${UKAR_SHUNT_MODE:-block}" != "off" ]; then',
    '      SHUNT_MAX="${UKAR_SHUNT_MIN_LINES:-350}"',
    '      INPUT_TEXT="${GROK_TOOL_INPUT:-}"',
    '      case "$INPUT_TEXT" in',
    '        *"offset"*|*"limit"*|*"|"*) ;;',
    "        *)",
    '          if [ -f "$INPUT_TEXT" ]; then',
    '            LINES="$(wc -l < "$INPUT_TEXT" 2>/dev/null | tr -d " " || echo 0)"',
    '            if [ "$LINES" -gt "$SHUNT_MAX" ] 2>/dev/null; then',
    '              echo "UKAR shunt gate: $INPUT_TEXT has $LINES lines (limit: $SHUNT_MAX). Use doc_summarize, file_read-section, or offset/limit." >&2',
    '              [ "${UKAR_SHUNT_MODE:-block}" = "warn" ] || exit 1',
    "            fi",
    "          fi",
    "          ;;",
    "      esac",
    "    fi",
    "    ;;",
    "  *write*|*edit*|*bash*|*shell*)",
    '    if [ -n "${UKAR_WORKER_ID:-}" ] && [ -z "${UKAR_CARD_DOING:-}" ]; then',
    '      echo "UKAR gate notice: confirm an assigned card is in doing via kanban_next-step." >&2',
    "    fi",
    '    if [ -f ".ukar/release-policy.yaml" ]; then',
    '      INPUT_TEXT="${GROK_TOOL_INPUT:-}"',
    '      CHAINED=0',
    '      case "$INPUT_TEXT" in',
    '        *";"*|*"&"*|*"|"*|*"',
    '"*) CHAINED=1 ;;',
    '      esac',
    '      case "$INPUT_TEXT" in',
    '        *"git "*"push"*)',
    '          if [ "$CHAINED" -eq 1 ] || ! printf "%s" "$INPUT_TEXT" | grep -qE "(^|[[:space:]])--dry-run([[:space:]]|$)"; then',
    '            echo "UKAR release gate: use release.push in ukar-security." >&2',
    '            exit 1',
    '          fi',
    '          ;;',
    '        *"gh pr create"*|*"gh pr merge"*|*"gh release create"*)',
    '          echo "UKAR release gate: use github.pr-create or github.pr-merge in ukar-security." >&2',
    '          exit 1',
    '          ;;',
    '      esac',
    '    fi',
    "    ;;",
    "esac",
    "exit 0",
    "",
  ].join("\n");
}

/** Thin front-door routing skill (< 150 tokens) shared across all harnesses. */
export function buildThinFrontDoorSkill() {
  return [
    "---",
    "name: ukar-frontdoor",
    "description: Compact UKAR front-door. Run kanban_next-step first.",
    "---",
    "<!-- UKAR-MANAGED-FRONTDOOR-SKILL v1 -->",
    "# UKAR Front-Door",
    "1. Call `kanban_next-step`; edit only with a card `doing`.",
    "2. Pass `workspace_id`; load `workspace_kb`/`tip` and search `domainmap_rag-search` before `file_read-section` or `doc_summarize`.",
    "3. Plan/validate first: Spock `formal-spec_*` for algorithms/FSMs.",
    "4. Read `ukar://ukar-mode`, `ukar://playbooks/{type}`, `ukar://worker-contract`.",
    "5. After compaction: `context.compact-resume`; dead ends: `context.failed-attempt-record`.",
    "",
  ].join("\n");
}

/** Cursor MDC rule wrapping the canonical ukar://ukar-mode task router. */
export function buildCursorUkarModeRule(ukarModeText) {
  return [
    "---",
    "description: UKAR task router mapping intents to playbooks, principles, and worker rules.",
    "alwaysApply: false",
    "---",
    "<!-- UKAR-MANAGED-CURSOR-RULE v1 -->",
    String(ukarModeText || "").trim(),
    "",
  ].join("\n");
}

/** Build zero-key local provider config routing OpenCode or Claude Code to Magnitude or Ollama. */
export function buildLocalProviderProfile(harness, localProvider, opts = {}) {
  const provider = String(localProvider || "none").toLowerCase();
  if (provider === "none") return null;

  const magOpenAI = opts.magnitudeUrl || DEFAULT_MAGNITUDE_OPENAI_URL;
  const magAnth = opts.magnitudeAnthropicUrl || DEFAULT_MAGNITUDE_ANTHROPIC_URL;
  const ollamaUrl = opts.ollamaUrl || DEFAULT_OLLAMA_URL;
  const model =
    opts.localModel ||
    (provider === "ollama" ? "gpt-oss:20b" : "hf:AtomicChat/Qwen4-35B-A3B-Uncensored-GGUF/recompute-20261205/gguf/Qwen4-35B-A3B-Uncensored-AD-IQ3_S-00001-of-00002.gguf");

  if (harness === "opencode") {
    const baseURL = provider === "ollama" ? `${ollamaUrl}/v1` : magOpenAI;
    const providerKey = provider === "ollama" ? "ukar-local-ollama" : "ukar-local-magnitude";
    return {
      provider: {
        [providerKey]: {
          npm: "@ai-sdk/openai-compatible",
          name: provider === "ollama" ? "UKAR Local Ollama" : "UKAR Local Magnitude",
          options: {
            baseURL,
            apiKey: "ukar-local-zero-key",
          },
          models: {
            [model]: { name: model },
          },
        },
      },
    };
  }

  if (harness === "claude") {
    const isOllama = provider === "ollama";
    return {
      env: {
        ANTHROPIC_BASE_URL: isOllama ? ollamaUrl : magAnth,
        ANTHROPIC_AUTH_TOKEN: isOllama ? "ollama" : "ukar-local-magnitude",
        ANTHROPIC_API_KEY: "",
        CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
      },
    };
  }

  return null;
}
