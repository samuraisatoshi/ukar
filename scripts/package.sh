#!/usr/bin/env bash
# Ukar distribution packaging: compiles + verifies the SPA, builds the binaries, bundles MCP, archives.
# Run from the project root: bash scripts/package.sh [--version v1.0.0] (--help for the other flags)
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${UKAR_VERSION:-$(git -C "${REPO_ROOT}" describe --tags --always --dirty 2>/dev/null || echo 'dev')}"
DIST_OUT="${REPO_ROOT}/dist/release"

log()  { printf '\033[0;34m[pkg]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: bash scripts/package.sh [--version VERSION] [--host-only] [--out DIR] [--allow-dirty]
  --version VERSION   version string baked into the binaries and archive names
  --host-only         build only the host platform (fast; for verification runs)
  --out DIR           output directory (default: dist/release)
  --allow-dirty       build from a dirty working tree (verification only, never a release)
  --inject-spa-fault MODE   verification seam: break the built SPA (empty|no-assets|dangling)
                      after the build so the package build must fail
The SPA is compiled first (npm ci, never a lockfile-ignoring install). The build stops when the
SPA output is empty or index.html references a file that is not in it.
EOF
}

ALLOW_DIRTY=0
HOST_ONLY=0
INJECT_SPA_FAULT=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) [[ $# -ge 2 && -n "$2" ]] || die "--version needs a value"; VERSION="$2"; shift 2 ;;
    --out) [[ $# -ge 2 && -n "$2" ]] || die "--out needs a directory"
           case "$2" in /*) DIST_OUT="$2" ;; *) DIST_OUT="${PWD}/$2" ;; esac
           shift 2 ;;
    --allow-dirty) ALLOW_DIRTY=1; shift ;;
    --host-only) HOST_ONLY=1; shift ;;
    --inject-spa-fault) [[ $# -ge 2 && -n "$2" ]] || die "--inject-spa-fault needs a mode"; INJECT_SPA_FAULT="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; die "unknown argument: $1" ;;
  esac
done
[[ "${DIST_OUT}" != "/" && "${DIST_OUT}" != "${REPO_ROOT}" ]] || die "refusing --out ${DIST_OUT}: the output directory is cleaned"

# shellcheck source=lib/spa-build.sh
source "${REPO_ROOT}/scripts/lib/spa-build.sh"
# shellcheck source=lib/go-toolchain.sh
source "${REPO_ROOT}/scripts/lib/go-toolchain.sh"

TARGETS=(
  "darwin/amd64"
  "darwin/arm64"
  "linux/amd64"
  "linux/arm64"
  "windows/amd64"
)
if [[ "${HOST_ONLY}" == "1" ]]; then
  command -v go &>/dev/null || die "go not found in PATH"
  TARGETS=("$(go env GOOS)/$(go env GOARCH)")
fi

# friendly_label maps a GOOS/GOARCH pair to the label used in the DOWNLOADABLE
# archive name only (CD-RELEASE-ARTIFACT-FRIENDLY-NAMES) — the cross-compile
# loop and every internal path still key off raw "${os}-${arch}" exactly as
# before. "amd64"/"arm64" read as near-identical strings at a glance and were
# the #1 source of devs grabbing the wrong download; windows ships a single
# variant today, so it drops the arch suffix entirely rather than imply a
# choice that doesn't exist.
friendly_label() {
  case "$1" in
    darwin/amd64)  echo "mac-intel" ;;
    darwin/arm64)  echo "mac-apple-silicon" ;;
    linux/amd64)   echo "linux-x86_64" ;;
    linux/arm64)   echo "linux-arm64" ;;
    windows/amd64) echo "windows" ;;
    *) die "friendly_label: no mapping for target '$1' — add one before shipping a new TARGETS entry" ;;
  esac
}

build_go() {
  log "Building Go binaries (version: ${VERSION})..."
  for target in "${TARGETS[@]}"; do
    local os="${target%%/*}" arch="${target##*/}"
    local outdir="${DIST_OUT}/go/${os}-${arch}"
    local ext=""; [[ "${os}" == "windows" ]] && ext=".exe"
    mkdir -p "${outdir}"

    log "  ukar-core ${os}/${arch}"
    GOOS="${os}" GOARCH="${arch}" CGO_ENABLED=0 \
      go build -mod=mod -trimpath -ldflags="-X main.version=${VERSION}" \
      -o "${outdir}/ukar-core${ext}" "${REPO_ROOT}/cmd/ukar-core/..."

    log "  ukar-migrate ${os}/${arch}"
    GOOS="${os}" GOARCH="${arch}" CGO_ENABLED=0 \
      go build -mod=mod -trimpath \
      -o "${outdir}/ukar-migrate${ext}" "${REPO_ROOT}/cmd/ukar-migrate/..."

    log "  ukar-install ${os}/${arch}"
    GOOS="${os}" GOARCH="${arch}" CGO_ENABLED=0 \
      go build -mod=mod -trimpath -ldflags="-X main.version=${VERSION}" \
      -o "${outdir}/ukar-install${ext}" "${REPO_ROOT}/cmd/ukar-install/..."

    log "  ukar-cli ${os}/${arch}"
    GOOS="${os}" GOARCH="${arch}" CGO_ENABLED=0 \
      go build -mod=mod -trimpath -ldflags="-X main.version=${VERSION}" \
      -o "${outdir}/ukar-cli${ext}" "${REPO_ROOT}/cmd/ukar-cli/..."

    # Fail closed: a binary built by a Go other than the go.mod toolchain line never ships.
    for bin in ukar-core ukar-migrate ukar-install ukar-cli; do
      assert_binary_toolchain "${REPO_ROOT}/go.mod" "${outdir}/${bin}${ext}" \
        || die "${bin} ${os}/${arch} was not built by the go.mod toolchain: install that Go (or allow GOTOOLCHAIN=auto) and rebuild"
    done
  done
  ok "Go binaries built"
}

bundle_mcp() {
  log "Bundling MCP servers..."
  local mcp="${REPO_ROOT}/ukar-mcp"
  [[ -f "${mcp}/package-lock.json" ]] || die "ukar-mcp/package-lock.json is missing: refusing an install without a lockfile"
  (cd "${mcp}" && npm ci --prefer-offline --no-audit --no-fund) || die "ukar-mcp: npm ci failed (no fallback to a lockfile-ignoring install)"
  (cd "${mcp}" && npm run bundle) || die "ukar-mcp: bundling failed"
  ok "MCP bundles ready in mcp/"
}

assemble() {
  log "Assembling distribution packages..."
  local config_files=("config/ukar.yaml" "config/ai-providers.yaml" "config/mcp.json.template")
  local script_files=(
    "scripts/install-macos.sh"
    "scripts/install-linux.sh"
    "scripts/install.ps1"
    "scripts/start-ukar.sh"
    "scripts/start-ukar.bat"
    "scripts/install-service.js"
    "scripts/register-all.js"
    "scripts/statusline-command.sh"
  )
  # Hook scripts the installers register in ~/.claude/settings.json — every file
  # referenced there MUST ship in the package (dangling refs broke v0.4.0).
  local hook_files=(
    "scripts/hooks/pretooluse-file-read-rag-hint.js"
    "scripts/hooks/rag-sync.js"
    # A2A (EP-123) — announce/receive/deregister + the modules they require. Every
    # file the installer registers/loads MUST ship or the install has dangling refs.
    "scripts/hooks/a2a-session.js"
    "scripts/hooks/a2a-receive.js"
    "scripts/hooks/a2a-stop.js"
    "scripts/hooks/a2a-subscribe.js"
    "scripts/hooks/a2a-client.js"
    # Required by a2a-session.js and a2a-stop.js (CD-A2A-WINDOWS-TRANSPORT): the
    # PID-file guard and the wait, and the clone alias of a second terminal.
    "scripts/hooks/a2a-proc.js"
    "scripts/hooks/a2a-clone-alias.js"
    "scripts/hooks/a2a-envelope.js"
    "scripts/hooks/a2a-guard.js"
    # Governance PreToolUse hook (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY) — thin
    # adapter over scripts/lib/ukar-policy.js, registered into Claude settings
    # by register_claude_hooks().
    "scripts/hooks/guardrails.js"
    "scripts/hooks/ukar-precompact.js"
    "scripts/hooks/pre-push"
    "scripts/hooks/pre-push-card-gate.mjs"
  )
  # Shared policy engine — imported by scripts/hooks/guardrails.js (Claude Code)
  # and by .opencode/plugins/ukar.ts (OpenCode). Both clients must ship these or
  # governance silently degrades to a no-op (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY).
  local lib_files=(
    "scripts/lib/ukar-policy.js"
    "scripts/lib/ukar-policy-shell.js"
    "scripts/lib/ukar-workspace-boundary.js"
    "scripts/lib/ukar-shunt.js"
    "scripts/lib/ukar-workspace-resolver.js"
    "scripts/lib/ukar-kanban-gate.js"
    # Imported by ukar-kanban-gate.js: the review gate Go test step (CD-KANBAN-REVIEW-GATE-GO-CACHE).
    "scripts/lib/ukar-go-test-gate.js"
    "scripts/lib/ukar-tool-ref.js"
    "scripts/lib/ukar-mans-violation.js"
    # A2A delivery in the OpenCode plugin's model context (CD-A2A-OPENCODE-INBOX-CONTEXT).
    "scripts/lib/ukar-a2a-inbox.js"
    "scripts/lib/harness-templates.js"
    "scripts/lib/pg-bootstrap.sh"
    "scripts/lib/ai-provider.sh"
  )
  # OpenCode governance plugin — registered into ~/.config/opencode/plugins/ by
  # register_opencode_plugin() (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY).
  local opencode_files=(
    ".opencode/plugins/ukar.ts"
  )

  for target in "${TARGETS[@]}"; do
    local os="${target%%/*}" arch="${target##*/}"
    local pkg_name="ukar-${VERSION}-$(friendly_label "${target}")"
    local pkg_dir="${DIST_OUT}/${pkg_name}"
    local ext=""; [[ "${os}" == "windows" ]] && ext=".exe"

    log "  ${pkg_name}"
    rm -rf "${pkg_dir}"
    mkdir -p "${pkg_dir}/bin" "${pkg_dir}/mcp" "${pkg_dir}/config" "${pkg_dir}/scripts"

    cp "${DIST_OUT}/go/${os}-${arch}/ukar-core${ext}"    "${pkg_dir}/bin/"
    cp "${DIST_OUT}/go/${os}-${arch}/ukar-migrate${ext}" "${pkg_dir}/bin/"
    cp "${DIST_OUT}/go/${os}-${arch}/ukar-install${ext}" "${pkg_dir}/bin/"
    cp "${DIST_OUT}/go/${os}-${arch}/ukar-cli${ext}"     "${pkg_dir}/bin/"
    chmod +x "${pkg_dir}/bin/"* 2>/dev/null || true

    cp "${REPO_ROOT}"/mcp/ukar-*.js "${pkg_dir}/mcp/"

    for f in "${config_files[@]}"; do
      [[ -f "${REPO_ROOT}/${f}" ]] && cp "${REPO_ROOT}/${f}" "${pkg_dir}/config/"
    done

    for f in "${script_files[@]}"; do
      [[ -f "${REPO_ROOT}/${f}" ]] || die "missing packaged script: ${f}"
      cp "${REPO_ROOT}/${f}" "${pkg_dir}/scripts/"
    done
    mkdir -p "${pkg_dir}/scripts/hooks"
    for f in "${hook_files[@]}"; do
      [[ -f "${REPO_ROOT}/${f}" ]] || die "missing packaged hook: ${f}"
      cp "${REPO_ROOT}/${f}" "${pkg_dir}/scripts/hooks/"
    done

    # Shared policy engine modules — guardrails.js (above) and the opencode
    # plugin (below) both import these at runtime (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY).
    mkdir -p "${pkg_dir}/scripts/lib"
    for f in "${lib_files[@]}"; do
      [[ -f "${REPO_ROOT}/${f}" ]] || die "missing packaged lib: ${f}"
      cp "${REPO_ROOT}/${f}" "${pkg_dir}/scripts/lib/"
    done

    # OpenCode governance plugin — parity with the Claude Code guardrails hook.
    mkdir -p "${pkg_dir}/.opencode/plugins"
    for f in "${opencode_files[@]}"; do
      [[ -f "${REPO_ROOT}/${f}" ]] || die "missing packaged opencode plugin: ${f}"
      cp "${REPO_ROOT}/${f}" "${pkg_dir}/.opencode/plugins/"
    done

    # A shipped script must not import a file the package leaves out: the explicit
    # lists above had no ukar-tool-ref.js while ukar-policy.js imported it, so the
    # installed policy engine could not load (CD-RELEASE-0-5-6).
    node "${REPO_ROOT}/scripts/verify-shipped-imports.mjs" "${pkg_dir}" \
      || die "a shipped script imports a file that ${pkg_name} does not contain"

    # Global slash commands (ensureGlobalCommands, internal/infra/httpapi/system)
    # syncs these into ~/.claude/commands/ and ~/.config/opencode/commands/ on
    # every bootstrap — a package without them silently ships with no global
    # commands at all (CD-INSTALLER-GLOBAL-COMMANDS-NEVER-PACKAGED).
    mkdir -p "${pkg_dir}/.ukar/commands/global"
    shopt -s nullglob
    global_command_files=("${REPO_ROOT}"/.ukar/commands/global/*.md)
    shopt -u nullglob
    [[ ${#global_command_files[@]} -gt 0 ]] || die "missing packaged global commands: .ukar/commands/global/*.md"
    for f in "${global_command_files[@]}"; do
      cp "${f}" "${pkg_dir}/.ukar/commands/global/"
    done

    chmod +x "${pkg_dir}/scripts/"*.sh 2>/dev/null || true
    chmod +x "${pkg_dir}/scripts/hooks/pre-push" 2>/dev/null || true

    for f in LICENSE NOTICE COMMERCIAL-LICENSE.md INSTALL.md INSTALL_LLM.md SETUP-GUIDE.md; do
      [[ -f "${REPO_ROOT}/${f}" ]] && cp "${REPO_ROOT}/${f}" "${pkg_dir}/"
    done

    # Per-package README.md — dist-readme.md.tmpl with __VERSION__ substituted.
    # Never hand-author this in dist/ directly: it's a build artifact and gets
    # discarded on the next clean `make package` (CD-INSTALL-PACKAGE-README-TEMPLATE).
    [[ -f "${REPO_ROOT}/packaging/dist-readme.md.tmpl" ]] || die "missing packaging/dist-readme.md.tmpl"
    sed "s/__VERSION__/${VERSION}/g" "${REPO_ROOT}/packaging/dist-readme.md.tmpl" > "${pkg_dir}/README.md"

    if [[ -d "${REPO_ROOT}/docs/oracle-guides" ]]; then
      mkdir -p "${pkg_dir}/docs"
      cp -R "${REPO_ROOT}/docs/oracle-guides" "${pkg_dir}/docs/"
    fi
    if [[ -f "${REPO_ROOT}/docs/Workspace-Portability.md" ]]; then
      mkdir -p "${pkg_dir}/docs"
      cp "${REPO_ROOT}/docs/Workspace-Portability.md" "${pkg_dir}/docs/"
    fi

    if [[ -d "${REPO_ROOT}/harness" ]]; then
      cp -R "${REPO_ROOT}/harness" "${pkg_dir}/harness"
    fi

    if [[ "${os}" == "windows" ]]; then
      (cd "${DIST_OUT}" && zip -r "${pkg_name}.zip" "${pkg_name}/")
      ok "  → ${pkg_name}.zip"
    else
      tar -czf "${DIST_OUT}/${pkg_name}.tar.gz" -C "${DIST_OUT}" "${pkg_name}/"
      ok "  → ${pkg_name}.tar.gz"
    fi
    rm -rf "${pkg_dir}"
  done
}

bundle_harnesses() {
  log "Bundling compiled harness trees..."
  node "${REPO_ROOT}/scripts/compile-harnesses.mjs" --check \
    || die "compiled harness trees drifted from canonical sources"
  local name="ukar-harnesses-${VERSION}"
  local stage="${DIST_OUT}/${name}"
  rm -rf "${stage}"
  mkdir -p "${stage}"
  cp -R "${REPO_ROOT}/harness/." "${stage}/"
  tar -czf "${DIST_OUT}/${name}.tar.gz" -C "${DIST_OUT}" "${name}/"
  rm -rf "${stage}"
  ok "  → ${name}.tar.gz"
}

checksums() {
  log "Generating SHA256SUMS..."
  cd "${DIST_OUT}"
  local archives=()
  shopt -s nullglob
  archives=(ukar-*.tar.gz ukar-*.zip)
  shopt -u nullglob
  [[ ${#archives[@]} -gt 0 ]] || die "no archives to checksum in ${DIST_OUT}"
  if command -v sha256sum &>/dev/null; then
    sha256sum "${archives[@]}" > SHA256SUMS
  else
    shasum -a 256 "${archives[@]}" > SHA256SUMS
  fi
  ok "SHA256SUMS written"
  cat SHA256SUMS
}

spa_exit_trap() {
  local rc=$?
  spa_restore_placeholder || rc=1
  exit "${rc}"
}

build_spa() {
  spa_build_web
  if [[ -n "${INJECT_SPA_FAULT}" ]]; then spa_inject_fault "${INJECT_SPA_FAULT}"; fi
  spa_verify_build "${REPO_ROOT}/${SPA_REL_DIR}"
}

main() {
  log "Ukar packager — version ${VERSION}"
  command -v go   &>/dev/null || die "go not found in PATH"
  command -v node &>/dev/null || die "node not found in PATH"
  command -v npm  &>/dev/null || die "npm not found in PATH"
  command -v git  &>/dev/null || die "git not found in PATH"

  # These must run BEFORE the SPA build, which overwrites the tracked placeholder.
  spa_assert_clean_tree "${ALLOW_DIRTY}"
  spa_assert_tracked_placeholder
  node "${REPO_ROOT}/scripts/compile-harnesses.mjs" --check \
    || die "compiled harness trees drifted from canonical sources"
  spa_arm_restore
  trap spa_exit_trap EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM

  mkdir -p "${DIST_OUT}"
  build_spa
  build_go
  bundle_mcp
  assemble
  bundle_harnesses
  checksums
  rm -rf "${DIST_OUT}/go"  # drop intermediate per-target binaries; publish only archives + SHA256SUMS

  ok "Packages ready in ${DIST_OUT}/"
  ls -lh "${DIST_OUT}/"ukar-*.tar.gz "${DIST_OUT}/"ukar-*.zip 2>/dev/null || true
}

main "$@"
