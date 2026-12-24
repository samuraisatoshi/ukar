#!/usr/bin/env bash
# UKAR local deploy — publishes dist/release/ to Azure Artifacts Universal Packages.
# Usage: bash scripts/deploy.sh --version v1.2.3 [--feed ukar] [--dry-run]
# Requires: az CLI with azure-devops extension, authenticated (az login or PAT via AZURE_DEVOPS_EXT_PAT).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${UKAR_VERSION:-}"
ORG="${UKAR_ADO_ORG:-https://dev.azure.com/example-org}"
PROJECT="${UKAR_ADO_PROJECT:-my-project}"
FEED="${UKAR_ARTIFACTS_FEED:-ukar}"
PACKAGE="ukar-core"
DRY_RUN=0
DIST_DIR="${REPO_ROOT}/dist/release"

log()  { printf '\033[0;34m[deploy]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }
warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*"; }

usage() {
  cat <<EOF
Usage: bash scripts/deploy.sh --version <VERSION> [OPTIONS]

Publishes dist/release/ to Azure Artifacts Universal Packages.

Options:
  --version <v>    Package version (e.g. v1.2.3). Also reads UKAR_VERSION env var.
  --feed <name>    Azure Artifacts feed name (default: ukar). Also reads UKAR_ARTIFACTS_FEED.
  --dry-run        Print az commands without executing them.
  -h, --help       Show this help message.

Environment:
  UKAR_VERSION          Fallback for --version
  UKAR_ARTIFACTS_FEED   Fallback for --feed
  AZURE_DEVOPS_EXT_PAT PAT token for unattended auth (optional)

Examples:
  bash scripts/deploy.sh --version v1.2.3
  make deploy VERSION=v1.2.3
  bash scripts/deploy.sh --version v1.2.3 --dry-run
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --feed)    FEED="$2";    shift 2 ;;
    --dry-run) DRY_RUN=1;   shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "Unknown argument: $1 (run with --help for usage)" ;;
  esac
done

check_prereqs() {
  command -v az &>/dev/null || die "az CLI not found. Install from https://aka.ms/installazurecli"

  local ext_ok=0
  az extension list --output tsv 2>/dev/null | grep -q "azure-devops" && ext_ok=1
  [[ "${ext_ok}" -eq 1 ]] || die "azure-devops extension not installed. Run: az extension add --name azure-devops"

  [[ -n "${VERSION}" ]] || die "--version is required (or set UKAR_VERSION)"

  [[ -d "${DIST_DIR}" ]] || die "dist/release/ not found — run 'make package VERSION=${VERSION}' first"

  local archive_count
  archive_count=$(find "${DIST_DIR}" -maxdepth 1 \( -name "*.tar.gz" -o -name "*.zip" \) 2>/dev/null | wc -l | tr -d ' ')
  [[ "${archive_count}" -gt 0 ]] || die "dist/release/ exists but contains no archives — run 'make package VERSION=${VERSION}' first"

  ok "Prereqs: az CLI + azure-devops ext + dist/release/ (${archive_count} archives)"
}

run_or_print() {
  if [[ "${DRY_RUN}" -eq 1 ]]; then
    printf '\033[0;33m[dry-run]\033[0m %s\n' "$*"
  else
    "$@"
  fi
}

deploy() {
  log "Publishing ${PACKAGE}@${VERSION} → feed:${FEED} (org: ${ORG})"
  log "Source: ${DIST_DIR}"

  if [[ "${DRY_RUN}" -eq 1 ]]; then
    warn "DRY RUN — no artifacts will be published"
  fi

  run_or_print az artifacts universal publish \
    --org    "${ORG}" \
    --project "${PROJECT}" \
    --scope  "project" \
    --feed   "${FEED}" \
    --name   "${PACKAGE}" \
    --version "${VERSION#v}" \
    --path   "${DIST_DIR}" \
    --description "UKAR ${VERSION} distribution"


  if [[ "${DRY_RUN}" -eq 0 ]]; then
    ok "Published ${PACKAGE}@${VERSION} to feed '${FEED}'"
    log "View at: ${ORG}/${PROJECT}/_artifacts/feed/${FEED}/upack/${PACKAGE}/versions/${VERSION}"
  fi
}

main() {
  log "UKAR deploy — version ${VERSION:-<unset>}, feed: ${FEED}"
  check_prereqs
  deploy
}

main "$@"
