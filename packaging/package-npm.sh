#!/usr/bin/env bash
# Generate npm packages from cross-compiled ukar-core binaries.
# Expects dist/ populated by build.sh (via `make package` or `make build-all`).
# Produces packaging/npm/packages/@ukar/ukar-core-<os>-<arch>/ directories
# ready for `npm pack` or `npm publish`.
#
# Usage: ./packaging/package-npm.sh <version>
#   version — semver string matching the binary build (e.g. 1.2.3)
set -euo pipefail

VERSION="${1:-${VERSION:-0.0.0-dev}}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(dirname "${HERE}")"
NPM_DIR="${HERE}/npm"
DIST_DIR="${ROOT}/dist"
PKG_OUT="${NPM_DIR}/packages"

need() { command -v "$1" >/dev/null 2>&1 || { echo "FATAL: '$1' not found" >&2; exit 1; }; }
need node
need npm

echo "Packaging ukar-core npm packages — version ${VERSION}"

# Parallel arrays: indices must stay aligned.
DIST_TARGETS=("darwin-arm64" "darwin-amd64" "linux-amd64" "linux-arm64" "windows-amd64")
NPM_SUFFIXES=("darwin-arm64" "darwin-x64"   "linux-x64"   "linux-arm64" "win32-x64")
NPM_OSES=("darwin"  "darwin" "linux" "linux" "win32")
NPM_CPUS=("arm64"   "x64"    "x64"   "arm64" "x64")
BIN_NAMES=("ukar-core" "ukar-core" "ukar-core" "ukar-core" "ukar-core.exe")

i=0
while [ $i -lt ${#DIST_TARGETS[@]} ]; do
  dist_target="${DIST_TARGETS[$i]}"
  npm_suffix="${NPM_SUFFIXES[$i]}"
  npm_os="${NPM_OSES[$i]}"
  npm_cpu="${NPM_CPUS[$i]}"
  bin_name="${BIN_NAMES[$i]}"
  i=$((i + 1))

  pkg_name="@ukar/ukar-core-${npm_suffix}"
  pkg_dir="${PKG_OUT}/@ukar/ukar-core-${npm_suffix}"

  src_bin="${DIST_DIR}/${dist_target}/ukar-core"
  [ "${dist_target}" = "windows-amd64" ] && src_bin="${DIST_DIR}/${dist_target}/ukar-core.exe"

  if [ ! -f "${src_bin}" ]; then
    echo "  WARN: binary not found for ${dist_target} (${src_bin}) — skipping" >&2
    continue
  fi

  mkdir -p "${pkg_dir}/bin"
  cp "${src_bin}" "${pkg_dir}/bin/${bin_name}"
  chmod +x "${pkg_dir}/bin/${bin_name}"

  cat > "${pkg_dir}/package.json" <<PKGJSON
{
  "name": "${pkg_name}",
  "version": "${VERSION}",
  "description": "ukar-core binary for ${npm_os}/${npm_cpu}",
  "os": ["${npm_os}"],
  "cpu": ["${npm_cpu}"],
  "bin": {
    "ukar-core": "./bin/${bin_name}"
  },
  "files": ["bin/"],
  "license": "AGPL-3.0-only",
  "repository": {
    "type": "git",
    "url": "https://github.com/samuraisatoshi/ukar"
  }
}
PKGJSON

  echo "  packaged ${pkg_name}"
done

# ── update @ukar/ukar meta package version ──────────────────────────────────────
META_PKG="${PKG_OUT}/@ukar/ukar/package.json"
node - "${VERSION}" "${META_PKG}" <<'NODEEOF'
const fs = require('fs');
const version = process.argv[2];
const pkgPath = process.argv[3];
const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
pkg.version = version;
for (const dep of Object.keys(pkg.optionalDependencies || {})) {
  pkg.optionalDependencies[dep] = version;
}
for (const dep of Object.keys(pkg.dependencies || {})) {
  pkg.dependencies[dep] = version;
}
fs.writeFileSync(pkgPath, JSON.stringify(pkg, null, 2) + '\n');
console.log('  updated @ukar/ukar version to', version);
NODEEOF

# ── @ukar/ukar-mcp: bundle the MCP servers + write package.json ─────────────────
MCP_DIR="${PKG_OUT}/@ukar/ukar-mcp"
mkdir -p "${MCP_DIR}/mcp"
if compgen -G "${ROOT}/mcp/*.js" > /dev/null; then
  cp "${ROOT}"/mcp/*.js "${MCP_DIR}/mcp/"
  echo "  bundled $(ls -1 "${MCP_DIR}/mcp" | wc -l | tr -d ' ') MCP servers into @ukar/ukar-mcp"
else
  echo "  WARN: no mcp/*.js in ${ROOT}/mcp — run 'npm --prefix ukar-mcp run bundle' first" >&2
fi
cat > "${MCP_DIR}/package.json" <<PKGJSON
{
  "name": "@ukar/ukar-mcp",
  "version": "${VERSION}",
  "description": "UKAR MCP server bundles — thin HTTP bridge over ukar-core (Claude Code / opencode).",
  "files": ["mcp/"],
  "license": "AGPL-3.0-only",
  "repository": {
    "type": "git",
    "url": "https://github.com/samuraisatoshi/ukar"
  }
}
PKGJSON
echo "  wrote @ukar/ukar-mcp package.json (version ${VERSION}, files: mcp/)"

# ── update ukar-mcp source package version ─────────────────────────────────────
MCP_SRC="${ROOT}/ukar-mcp/package.json"
node - "${VERSION}" "${MCP_SRC}" <<'NODEEOF'
const fs = require('fs');
const version = process.argv[2];
const pkgPath = process.argv[3];
const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8'));
pkg.version = version;
fs.writeFileSync(pkgPath, JSON.stringify(pkg, null, 2) + '\n');
console.log('  updated ukar-mcp source version to', version);
NODEEOF

# ── @ukar/ukar: embed governance (guardrails.js hook + opencode plugin) ─────────
# Mirrors scripts/package.sh's hook_files/lib_files/opencode_files die()-guard
# pattern (CD-INSTALLER-GOVERNANCE-OPENCODE-PARITY). Unlike the zip/tar.gz
# installers, the npm package has no separate "UKAR_DIR" checkout to point
# UKAR_CORE_REPO at — these files ship INSIDE @ukar/ukar itself so postinstall.js
# can wire governance from a plain `npm install -g @ukar/ukar` with no other
# repo present (CD-NPM-AZURE-ARTIFACTS-GOVERNANCE-PUBLISH).
die() { echo "FATAL: $*" >&2; exit 1; }
UKAR_META_DIR="${PKG_OUT}/@ukar/ukar"
GOV_DIR="${UKAR_META_DIR}/governance"
rm -rf "${GOV_DIR}"
mkdir -p "${GOV_DIR}/hooks" "${GOV_DIR}/lib" "${GOV_DIR}/opencode-plugin"

GOV_HOOK_FILES=("scripts/hooks/guardrails.js" "scripts/hooks/a2a-guard.js")
for f in "${GOV_HOOK_FILES[@]}"; do
  [ -f "${ROOT}/${f}" ] || die "missing governance hook: ${f}"
  cp "${ROOT}/${f}" "${GOV_DIR}/hooks/"
done

GOV_LIB_FILES=(
  "scripts/lib/ukar-policy.js"
  "scripts/lib/ukar-policy-shell.js"
  "scripts/lib/ukar-workspace-boundary.js"
  "scripts/lib/ukar-shunt.js"
  "scripts/lib/ukar-workspace-resolver.js"
  "scripts/lib/ukar-kanban-gate.js"
  "scripts/lib/ukar-go-test-gate.js"
  "scripts/lib/ukar-tool-ref.js"
  "scripts/lib/ukar-mans-violation.js"
  "scripts/lib/ukar-a2a-inbox.js"
)
for f in "${GOV_LIB_FILES[@]}"; do
  [ -f "${ROOT}/${f}" ] || die "missing governance lib: ${f}"
  cp "${ROOT}/${f}" "${GOV_DIR}/lib/"
done

GOV_OPENCODE_FILES=(".opencode/plugins/ukar.ts")
for f in "${GOV_OPENCODE_FILES[@]}"; do
  [ -f "${ROOT}/${f}" ] || die "missing opencode governance plugin: ${f}"
  cp "${ROOT}/${f}" "${GOV_DIR}/opencode-plugin/"
done
echo "  embedded governance (hooks/lib/opencode-plugin) into @ukar/ukar"

echo "Done. npm packages in ${PKG_OUT}/"
