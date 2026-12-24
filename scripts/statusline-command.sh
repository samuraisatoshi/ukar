#!/usr/bin/env bash
# Claude Code status line — Powerline style (3 rows)
# Requires Nerd Font / Powerline-patched font in terminal

input=$(cat)

# ── Claude Code data ──────────────────────────────────────────────────────────
cwd=$(echo "$input"   | jq -r '.workspace.current_dir // .cwd // "?"')
model=$(echo "$input" | jq -r '.model.display_name // "?"')
used=$(echo "$input"  | jq -r '.context_window.used_percentage // empty')
remaining=$(echo "$input" | jq -r '.context_window.remaining_percentage // empty')
cwd_short="${cwd/#$HOME/\~}"

# ── Powerline glyphs ──────────────────────────────────────────────────────────
PL=$''   # filled right arrow ▶
PL_L=$'' # filled left arrow ◀ (for right-align if needed)
RESET=$'\033[0m'

# ── Segment builder ───────────────────────────────────────────────────────────
# seg "text" fg_256 bg_256 [next_bg_256|-]
# Prints: [bg][fg] text [fg=bg,bg=next]▶
seg() {
  local text="$1" fg="$2" bg="$3" next="${4:--}"
  printf '\033[48;5;%sm\033[38;5;%sm %s ' "$bg" "$fg" "$text"
  if [ "$next" = "-" ]; then
    printf '\033[0m\033[38;5;%sm%s%s' "$bg" "$PL" "$RESET"
  else
    printf '\033[38;5;%sm\033[48;5;%sm%s' "$bg" "$next" "$PL"
  fi
}

# ── UKAR config ────────────────────────────────────────────────────────────────
UKAR="http://127.0.0.1:6583"

# ── Git remote parse ──────────────────────────────────────────────────────────
REMOTE=$(git -C "${cwd/#\~/$HOME}" remote get-url ado 2>/dev/null \
      || git -C "${cwd/#\~/$HOME}" remote get-url origin 2>/dev/null || echo "")
REPO_HOST=""; REPO_OWNER=""; REPO_PROJECT=""; REPO_NAME=""
if [[ "$REMOTE" == *"dev.azure.com"* ]]; then
  REPO_HOST="dev.azure.com"
  REPO_OWNER=$(echo "$REMOTE" | sed -E 's|.*v3/([^/]+)/.*|\1|')
  REPO_PROJECT=$(echo "$REMOTE" | sed -E 's|.*v3/[^/]+/([^/]+)/.*|\1|')
  REPO_NAME=$(echo "$REMOTE"   | sed -E 's|.*v3/[^/]+/[^/]+/([^/]+)$|\1|')
elif [[ "$REMOTE" == *"github.com"* ]]; then
  REPO_HOST="github.com"
  REPO_OWNER=$(echo "$REMOTE" | sed -E 's|.*github.com[:/]([^/]+)/.*|\1|')
  REPO_PROJECT=$(echo "$REMOTE" | sed -E 's|.*github.com[:/][^/]+/([^/.]+).*|\1|')
fi

# ── Resolve workspace from CWD (source of truth) ─────────────────────────────
_wsresolve=$(mktemp)
curl -sf --max-time 0.8 -H "Content-Type: application/json" \
  -X POST "$UKAR/tools/workspace.resolve-path" \
  -d "{\"path\":\"${cwd/#\~/$HOME}\"}" > "$_wsresolve" 2>/dev/null
CWD_WS=$(python3 -c "import sys,json; d=json.load(open('$_wsresolve')); print(d.get('workspace',{}).get('ID',''))" 2>/dev/null)
rm -f "$_wsresolve"

# Workspace = CWD-resolved ONLY. Env var is never a fallback — it's stale session state.
WS="$CWD_WS"

# For API calls we need a non-empty value; use CWD workspace or skip entirely.
WS_FOR_API="$WS"

# C must be defined AFTER workspace resolution so WS_FOR_API is populated.
C="curl -sf --max-time 0.8 -H Content-Type:application/json -H X-Ukar-Workspace:${WS_FOR_API}"

# Alert flag: env var differs from what CWD resolves to (stale session context).
WS_STALE=0
[ -n "$CWD_WS" ] && [ -n "$UKAR_WORKSPACE_ID" ] && [ "$CWD_WS" != "$UKAR_WORKSPACE_ID" ] && WS_STALE=1

# ── Parallel API calls + SSH credential check ─────────────────────────────────
_tok=$(mktemp); _stats=$(mktemp); _epics=$(mktemp); _prs=$(mktemp); _cred=$(mktemp)
trap 'rm -f "$_tok" "$_stats" "$_epics" "$_prs" "$_cred"' EXIT

$C -X POST "$UKAR/tools/token.summary" -d "{}" > "$_tok" 2>/dev/null &
$C -X POST "$UKAR/tools/kanban.board-stats" \
   -d "{\"workspace_id\":\"$WS_FOR_API\"}" > "$_stats" 2>/dev/null &
$C -X POST "$UKAR/tools/kanban.epic-list" \
   -d "{}" > "$_epics" 2>/dev/null &
[ -n "$REPO_PROJECT" ] && $C -X POST "$UKAR/tools/azure-pr-list" \
   -d "{\"project_id\":\"$REPO_PROJECT\",\"repository_id\":\"$REPO_NAME\",\"status\":\"active\"}" \
   > "$_prs" 2>/dev/null &
# SSH credential check
if [[ "$REPO_HOST" == *"azure"* ]]; then
  (ssh -o ConnectTimeout=1 -o BatchMode=yes -T git@ssh.dev.azure.com 2>&1 \
    | grep -q "remote:" && echo "ok" || echo "fail") > "$_cred" 2>/dev/null &
elif [[ "$REPO_HOST" == *"github"* ]]; then
  (ssh -o ConnectTimeout=1 -o BatchMode=yes -T git@github.com 2>&1 \
    | grep -qiE "successfully authenticated|hi " && echo "ok" || echo "fail") > "$_cred" 2>/dev/null &
fi
wait

# ── L1: Claude context ────────────────────────────────────────────────────────
# Colors: salmon(88) → dark-rose(53) → teal(23) → dark-navy(17) → end
ctx_str="—"
if [ -n "$used" ] && [ -n "$remaining" ]; then
  ui=$(printf "%.0f" "$used"); ri=$(printf "%.0f" "$remaining")
  ctx_str="󰾅 ${ui}% · ${ri}%"
fi
branch=$(git -C "${cwd/#\~/$HOME}" rev-parse --abbrev-ref HEAD 2>/dev/null || echo "?")

L1=""
L1+=$(seg "󰚩 $model" 255 88 53)
L1+=$(seg "$ctx_str" 255 53 17)
L1+=$(seg "󰉋 $cwd_short" 255 17 -)

# ── L2: Workspace context — cost + epics + full board gates ───────────────────
# Colors: dark-red(52) → forest(22) → dark-teal(23) → dark-blue(17) → end
total_cost="Σ —"
[ -s "$_tok" ] && raw=$(jq -r '.costUsd//empty' "$_tok" 2>/dev/null) \
  && [ -n "$raw" ] && total_cost="Σ \$$(printf '%.2f' "$raw")"

# Open epics (non-done, non-discarded)
ep_open=0
[ -s "$_epics" ] && ep_open=$(jq '[.[]|select(.status!="done" and .status!="discarded")]|length' \
  "$_epics" 2>/dev/null || echo 0)

# Board gates from board-stats (all workspace cards)
gate_str=""
if [ -s "$_stats" ]; then
  bl=$(jq -r '.ByStatus.backlog   // 0' "$_stats" 2>/dev/null)
  gr=$(jq -r '.ByStatus.grooming  // 0' "$_stats" 2>/dev/null)
  rd=$(jq -r '.ByStatus.ready     // 0' "$_stats" 2>/dev/null)
  do=$(jq -r '.ByStatus.doing     // 0' "$_stats" 2>/dev/null)
  rv=$(jq -r '(.ByStatus.review//0)+(.ByStatus.tested//0)' "$_stats" 2>/dev/null)
  dn=$(jq -r '.ByStatus.done      // 0' "$_stats" 2>/dev/null)
  bk=$(jq -r '.ByStatus.blocked   // 0' "$_stats" 2>/dev/null)
  parts=()
  [ "$bk" -gt 0 ] && parts+=("${RED}Blocked:${BOLD}${bk}${R}")
  [ "$bl" -gt 0 ] && parts+=("${DIM}Backlog:${BOLD}${bl}${R}")
  [ "$gr" -gt 0 ] && parts+=("${DIM}Grooming:${BOLD}${gr}${R}")
  [ "$rd" -gt 0 ] && parts+=("Ready:${BOLD}${rd}${R}")
  [ "$do" -gt 0 ] && parts+=("${GREEN}${BOLD}Doing:${BOLD}${do}${R}")
  [ "$rv" -gt 0 ] && parts+=("Review:${BOLD}${rv}${R}")
  [ "$dn" -gt 0 ] && parts+=("${DIM}Done:${BOLD}${dn}${R}")
  [ ${#parts[@]} -gt 0 ] && gate_str=$(IFS='  '; echo "${parts[*]}")
fi

# Workspace label: CWD-resolved or "?" if UKAR offline/unregistered
if [ -n "$WS" ]; then
  ws_label="󱂬 $WS"
  [ "$WS_STALE" = "1" ] && ws_label="󱂬 $WS ⚠ session:$UKAR_WORKSPACE_ID"
else
  ws_label="󱂬 ?"
fi

# Define extra color vars used in gate_str (inline, no background)
R=$'\033[0m'
RED=$'\033[38;5;203m'
GREEN=$'\033[38;5;118m'
BOLD=$'\033[1m'
DIM=$'\033[2m'

L2=""
if [ "$WS_STALE" = "1" ]; then
  L2+=$(seg "󱂬 $WS" 16 220 196)
  L2+=$(seg "⚠ session:$UKAR_WORKSPACE_ID" 255 196 22)
else
  L2+=$(seg "󱂬 $WS" 16 220 22)
fi
L2+=$(seg "󰱲 $total_cost" 255 22 23)
L2+=$(seg "󱙺 EP:${ep_open}" 255 23 17)
[ -n "$gate_str" ] && L2+=$(seg "$gate_str" 255 17 -) || L2+=$(seg "—" 245 17 -)

# ── L3: Repo context ──────────────────────────────────────────────────────────
L3=""
if [ -n "$REPO_HOST" ]; then
  pr_str="PRs: —"
  if [ -s "$_prs" ]; then
    pr_count=$(jq -r '.count // (.pull_requests|length) // 0' "$_prs" 2>/dev/null || echo 0)
    if [ "$pr_count" -gt 0 ]; then
      pr_titles=$(jq -r '[.pull_requests[].title] | map(.[0:30]) | join("  ·  ")' "$_prs" 2>/dev/null)
      pr_str="PRs:${pr_count}  {${pr_titles}}"
    else
      pr_str="PRs: 0"
    fi
  fi
  # Repo host icon: Azure vs GitHub
  if [[ "$REPO_HOST" == *"azure"* ]]; then
    host_icon="󰠀"
  else
    host_icon="󰊤"
  fi
  # Credential indicator
  cred_result=$(cat "$_cred" 2>/dev/null)
  if [ "$cred_result" = "ok" ]; then
    cred_seg="󰒓"   # key icon — valid
    cred_bg=22      # forest green bg
    cred_fg=255
  elif [ "$cred_result" = "fail" ]; then
    cred_seg="󰌚"   # key-off icon — invalid
    cred_bg=88      # dark red bg
    cred_fg=255
  else
    cred_seg="󰒓"   # unknown (no check ran or timeout)
    cred_bg=239     # dark grey bg
    cred_fg=245
  fi

  L3+=$(seg "${host_icon} $REPO_HOST" 255 24 29)
  L3+=$(seg "󱢦 ${REPO_OWNER}/${REPO_PROJECT}" 255 29 "$cred_bg")
  L3+=$(seg "$cred_seg" "$cred_fg" "$cred_bg" 23)
  L3+=$(seg "󰘬 $branch" 255 23 58)
  L3+=$(seg "󰜝 $pr_str" 255 58 -)
fi

# ── Output ────────────────────────────────────────────────────────────────────
printf '%s\n' "$L1"
printf '%s\n' "$L2"
[ -n "$L3" ] && printf '%s\n' "$L3"
