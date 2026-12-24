#!/usr/bin/env bash
# bootstrap-governance-skills.sh
# Install UKAR governance skills + agents globally under ~/.claude/.
#   commands: .claude/commands/*-ukar.md -> ~/.claude/commands/
#   agents:   .claude/agents/*.md       -> ~/.claude/agents/
# Usage: ./scripts/bootstrap-governance-skills.sh [--dry-run]
#
# Idempotent: skips files already installed with identical content.
# Dry-run: lists what would be installed without copying.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DRY_RUN=false

for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=true ;;
    --help)
      echo "Usage: $0 [--dry-run]"
      echo "  --dry-run  List files that would be installed without copying"
      exit 0 ;;
    *) echo "Unknown flag: $arg" >&2; exit 1 ;;
  esac
done

installed=0
skipped=0
would_install=0

# install_glob SRC_DIR DEST_DIR FIND_PATTERN LABEL
# Copies matching files from SRC_DIR to DEST_DIR, honoring $DRY_RUN and
# skipping byte-identical files. A missing SRC_DIR is a no-op (returns 0).
install_glob() {
  local src="$1" dest="$2" pattern="$3" label="$4"
  [[ -d "$src" ]] || return 0
  mkdir -p "$dest"

  while IFS= read -r -d '' src_file; do
    local filename dest_file
    filename="$(basename "$src_file")"
    dest_file="$dest/$filename"

    if [[ "$DRY_RUN" == true ]]; then
      if [[ -f "$dest_file" ]] && cmp -s "$src_file" "$dest_file"; then
        echo "  skip (identical): $label/$filename"
      else
        echo "  would install:    $label/$filename -> $dest_file"
        ((would_install++)) || true
      fi
    else
      if [[ -f "$dest_file" ]] && cmp -s "$src_file" "$dest_file"; then
        ((skipped++)) || true
      else
        cp "$src_file" "$dest_file"
        echo "  installed: $label/$filename"
        ((installed++)) || true
      fi
    fi
  done < <(find "$src" -maxdepth 1 -name "$pattern" -print0 | sort -z)
}

if [[ ! -d "$ROOT/.claude/commands" ]]; then
  echo "ERROR: source directory not found: $ROOT/.claude/commands" >&2
  exit 1
fi

install_glob "$ROOT/.claude/commands" "${HOME}/.claude/commands" "*-ukar.md" "commands"
install_glob "$ROOT/.claude/agents"   "${HOME}/.claude/agents"   "*.md"     "agents"

echo ""
if [[ "$DRY_RUN" == true ]]; then
  echo "Dry-run complete. Would install: $would_install file(s)."
  echo "Run without --dry-run to apply."
else
  echo "Done. Installed: $installed | Skipped (identical): $skipped"
  echo "Skills + agents available in all Claude Code projects via ~/.claude/"
fi

# OpenCode integration (optional — skip if opencode not configured)
OPENCODE_CONFIG="${HOME}/.config/opencode/config.json"
if [[ -f "$OPENCODE_CONFIG" ]] && command -v opencode &>/dev/null; then
  echo ""
  echo "OpenCode detected. Files installed under ~/.claude/ are available to opencode."
  echo "Restart opencode to pick up new commands/agents."
fi
