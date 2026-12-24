#!/bin/sh
# UKAR-MANAGED-HOOK v1
# Remind governed Grok Build workers to obey the doing-card gate.
set -eu
TOOL_NAME="${GROK_TOOL_NAME:-}"
case "$TOOL_NAME" in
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
