#!/bin/sh
# UKAR-MANAGED-HOOK v1
# Remind governed Grok Build workers to obey the doing-card and shunt gates.
set -eu
TOOL_NAME="${GROK_TOOL_NAME:-}"
case "$TOOL_NAME" in
  *read*|*cat*)
    if [ "${UKAR_RECOVERY_MODE:-0}" != "1" ] && [ "${UKAR_SHUNT_MODE:-block}" != "off" ]; then
      SHUNT_MAX="${UKAR_SHUNT_MIN_LINES:-350}"
      INPUT_TEXT="${GROK_TOOL_INPUT:-}"
      case "$INPUT_TEXT" in
        *"offset"*|*"limit"*|*"|"*) ;;
        *)
          if [ -f "$INPUT_TEXT" ]; then
            LINES="$(wc -l < "$INPUT_TEXT" 2>/dev/null | tr -d " " || echo 0)"
            if [ "$LINES" -gt "$SHUNT_MAX" ] 2>/dev/null; then
              echo "UKAR shunt gate: $INPUT_TEXT has $LINES lines (limit: $SHUNT_MAX). Use doc_summarize, file_read-section, or offset/limit." >&2
              [ "${UKAR_SHUNT_MODE:-block}" = "warn" ] || exit 1
            fi
          fi
          ;;
      esac
    fi
    ;;
  *write*|*edit*|*bash*|*shell*)
    if [ -n "${UKAR_WORKER_ID:-}" ] && [ -z "${UKAR_CARD_DOING:-}" ]; then
      echo "UKAR gate notice: confirm an assigned card is in doing via kanban_next-step." >&2
    fi
    if [ -f ".ukar/release-policy.yaml" ]; then
      INPUT_TEXT="${GROK_TOOL_INPUT:-}"
      CHAINED=0
      case "$INPUT_TEXT" in
        *";"*|*"&"*|*"|"*|*"
"*) CHAINED=1 ;;
      esac
      case "$INPUT_TEXT" in
        *"git "*"push"*)
          if [ "$CHAINED" -eq 1 ] || ! printf "%s" "$INPUT_TEXT" | grep -qE "(^|[[:space:]])--dry-run([[:space:]]|$)"; then
            echo "UKAR release gate: use release.push in ukar-security." >&2
            exit 1
          fi
          ;;
        *"gh pr create"*|*"gh pr merge"*|*"gh release create"*)
          echo "UKAR release gate: use github.pr-create or github.pr-merge in ukar-security." >&2
          exit 1
          ;;
      esac
    fi
    ;;
esac
exit 0
