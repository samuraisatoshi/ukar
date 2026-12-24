#!/usr/bin/env bash
# Shared SPA helpers for scripts/package.sh and scripts/verify-package-spa.sh.
# Sourced, never executed. The caller sets REPO_ROOT; log/ok/warn/die default below.

SPA_REL_DIR="internal/infra/webui/spa"
SPA_REL_INDEX="${SPA_REL_DIR}/index.html"
SPA_MOUNT="/web/"
SPA_RESTORE_ARMED=0
SPA_INDEX_BACKUP=""

declare -F die  >/dev/null 2>&1 || die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }
declare -F log  >/dev/null 2>&1 || log()  { printf '\033[0;34m[pkg]\033[0m %s\n' "$*"; }
declare -F ok   >/dev/null 2>&1 || ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
declare -F warn >/dev/null 2>&1 || warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*" >&2; }
spa_err() { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; }

# spa_list_refs HTML — prints the local files HTML references (src/href), relative
# to the SPA root, sorted and unique. Returns 1 on a reference outside /web/.
spa_list_refs() {
  local html="$1" values ref out=""
  [[ -f "${html}" ]] || { spa_err "spa_list_refs: no such file: ${html}"; return 1; }
  values="$(tr '\r\n\t' '   ' < "${html}" \
    | grep -oE "(src|href)[[:space:]]*=[[:space:]]*(\"[^\"]*\"|'[^']*')" \
    | sed -E "s/^(src|href)[[:space:]]*=[[:space:]]*[\"']//; s/[\"']\$//" || true)"
  while IFS= read -r ref; do
    ref="${ref%%#*}"
    ref="${ref%%\?*}"
    case "${ref}" in
      ""|http://*|https://*|//*|data:*|mailto:*|javascript:*|blob:*) continue ;;
      /web/*) ref="${ref#/web/}" ;;
      /*) spa_err "reference '${ref}' points outside the ${SPA_MOUNT} mount"; return 1 ;;
      ../*|*/../*) spa_err "reference '${ref}' escapes the SPA root"; return 1 ;;
      ./*) ref="${ref#./}" ;;
    esac
    [[ -n "${ref}" ]] || continue
    out="${out}${ref}"$'\n'
  done <<< "${values}"
  printf '%s' "${out}" | sort -u
}

# spa_assert_refs_nonvacuous REFS WHAT — a pass over zero references proves nothing.
spa_assert_refs_nonvacuous() {
  local refs="$1" what="$2" ref js=0
  [[ -n "${refs}" ]] || die "${what} references no built asset: it is the neutral placeholder or an empty build"
  while IFS= read -r ref; do
    case "${ref}" in *.js|*.mjs) js=$((js + 1)) ;; esac
  done <<< "${refs}"
  [[ "${js}" -gt 0 ]] || die "${what} references no JavaScript entry"
}

# spa_verify_build DIR — DIR must hold index.html plus every file it references.
spa_verify_build() {
  local dir="$1" index refs ref missing="" count=0 others
  index="${dir}/index.html"
  [[ -d "${dir}" ]] || die "SPA output directory missing: ${dir}"
  [[ -s "${index}" ]] || die "SPA output is empty: ${index} is missing or zero bytes"
  others="$(find "${dir}" -type f ! -path "${index}" | wc -l | tr -d ' ')"
  [[ "${others}" -gt 0 ]] || die "SPA output is empty: ${dir} holds only index.html and no assets"
  refs="$(spa_list_refs "${index}")" || die "${index} has a reference that cannot resolve under ${SPA_MOUNT}"
  spa_assert_refs_nonvacuous "${refs}" "${index}"
  while IFS= read -r ref; do
    count=$((count + 1))
    [[ -s "${dir}/${ref}" ]] || missing="${missing}  ${ref}"$'\n'
  done <<< "${refs}"
  [[ -z "${missing}" ]] || die "index.html references files missing from the SPA output:"$'\n'"${missing}"
  ok "SPA output verified: index.html and its ${count} referenced file(s) are present"
}

# spa_assert_clean_tree ALLOW — refuses a dirty tree unless ALLOW=1.
spa_assert_clean_tree() {
  local allow="$1" dirty
  dirty="$(git -C "${REPO_ROOT}" status --porcelain)" || die "git status failed in ${REPO_ROOT}"
  if [[ -n "${dirty}" && "${allow}" != "1" ]]; then
    spa_err "working tree is dirty; a release must be built from a committed tree:"
    printf '%s\n' "${dirty}" | sed -n '1,20p' >&2
    die "commit or restore the changes (a built ${SPA_REL_INDEX} is restored with: git checkout -- ${SPA_REL_INDEX}), or pass --allow-dirty for a verification run"
  fi
  [[ -z "${dirty}" ]] || warn "building from a dirty tree (--allow-dirty): not a releasable build"
}

# spa_assert_tracked_placeholder — HEAD's index.html must be neutral, with no asset reference.
spa_assert_tracked_placeholder() {
  local tmp refs
  tmp="$(mktemp)"
  git -C "${REPO_ROOT}" show "HEAD:${SPA_REL_INDEX}" > "${tmp}" 2>/dev/null \
    || { rm -f "${tmp}"; die "cannot read HEAD:${SPA_REL_INDEX}: the tracked SPA placeholder is missing"; }
  [[ -s "${tmp}" ]] || { rm -f "${tmp}"; die "HEAD:${SPA_REL_INDEX} is empty"; }
  if grep -q 'assets/' "${tmp}"; then
    rm -f "${tmp}"
    die "HEAD:${SPA_REL_INDEX} references assets/: a built (hashed) index.html was committed over the neutral placeholder"
  fi
  refs="$(spa_list_refs "${tmp}")" || { rm -f "${tmp}"; die "HEAD:${SPA_REL_INDEX} has an unresolvable reference"; }
  rm -f "${tmp}"
  [[ -z "${refs}" ]] || die "HEAD:${SPA_REL_INDEX} references local files (${refs//$'\n'/ }): the tracked placeholder must stay neutral"
  ok "Tracked SPA placeholder at HEAD is neutral (no asset reference)"
}

# spa_on_disk_is_placeholder — success when the working-tree index.html equals HEAD's placeholder.
spa_on_disk_is_placeholder() {
  git -C "${REPO_ROOT}" show "HEAD:${SPA_REL_INDEX}" 2>/dev/null | cmp -s - "${REPO_ROOT}/${SPA_REL_INDEX}"
}

# spa_arm_restore — from here on the placeholder is restored by spa_restore_placeholder.
spa_arm_restore() {
  if [[ -f "${REPO_ROOT}/${SPA_REL_INDEX}" ]] && ! spa_on_disk_is_placeholder; then
    SPA_INDEX_BACKUP="$(mktemp)"
    cp "${REPO_ROOT}/${SPA_REL_INDEX}" "${SPA_INDEX_BACKUP}"
    warn "${SPA_REL_INDEX} differs from HEAD; it will be reset to the placeholder (previous copy: ${SPA_INDEX_BACKUP})"
  fi
  SPA_RESTORE_ARMED=1
}

# spa_restore_placeholder — idempotent; run it from an EXIT trap.
spa_restore_placeholder() {
  [[ "${SPA_RESTORE_ARMED}" == "1" ]] || return 0
  SPA_RESTORE_ARMED=0
  git -C "${REPO_ROOT}" checkout -- "${SPA_REL_INDEX}" || { spa_err "could not restore ${SPA_REL_INDEX} from HEAD"; return 1; }
  spa_on_disk_is_placeholder || { spa_err "${SPA_REL_INDEX} still differs from HEAD after the restore"; return 1; }
  log "Restored the tracked placeholder ${SPA_REL_INDEX}"
}

# spa_build_web — lockfile-verified install, then the Vite build into the SPA directory.
spa_build_web() {
  local web="${REPO_ROOT}/ukar-web"
  [[ -f "${web}/package-lock.json" ]] || die "ukar-web/package-lock.json is missing: refusing an install without a lockfile"
  log "Installing ukar-web dependencies (npm ci, lockfile-verified)..."
  (cd "${web}" && npm ci --no-audit --no-fund) || die "ukar-web: npm ci failed (no fallback to a lockfile-ignoring install)"
  log "Compiling the SPA (npm run build -> ${SPA_REL_DIR}/)..."
  (cd "${web}" && npm run build) || die "ukar-web: the SPA build failed"
}

# spa_inject_fault MODE — verification seam: breaks the built output (empty|no-assets|dangling).
spa_inject_fault() {
  local mode="$1" dir="${REPO_ROOT}/${SPA_REL_DIR}" first
  warn "INJECTING SPA FAULT '${mode}' (verification only): this package build must fail"
  case "${mode}" in
    empty) find "${dir}" -mindepth 1 -delete ;;
    no-assets) rm -rf "${dir}/assets" ;;
    dangling)
      first="$(spa_list_refs "${dir}/index.html" | sed -n '1p')"
      [[ -n "${first}" ]] || die "spa_inject_fault: no referenced file to remove"
      rm -f "${dir}/${first}" ;;
    *) die "unknown --inject-spa-fault mode '${mode}' (empty|no-assets|dangling)" ;;
  esac
}
