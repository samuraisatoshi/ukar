#!/usr/bin/env bash
# Package and optionally publish Ukar Conda artifacts (CEP-14) with rattler-build.
# Usage:
#   bash packaging/conda/publish.sh --version v1.24.0 [--recipe PATH] \
#     [--channel samuraisatoshi/tap] [--registry prefix|anaconda] [--dry-run]
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VERSION=""
RECIPE="${HERE}/../out/conda/recipe.yaml"
CHANNEL="${CONDA_CHANNEL:-samuraisatoshi/tap}"
REGISTRY="${CONDA_REGISTRY:-prefix}"
OUT_DIR="${HERE}/../out/conda-pkgs"
DRY_RUN=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)  VERSION="${2:?}"; shift 2 ;;
    --recipe)   RECIPE="${2:?}"; shift 2 ;;
    --channel)  CHANNEL="${2:?}"; shift 2 ;;
    --registry) REGISTRY="${2:?}"; shift 2 ;;
    --out-dir)  OUT_DIR="${2:?}"; shift 2 ;;
    --dry-run)  DRY_RUN=1; shift ;;
    -h|--help)
      sed -n '2,6p' "$0"
      exit 0
      ;;
    *) echo "FATAL: unknown option: $1" >&2; exit 2 ;;
  esac
done

[[ -n "${VERSION}" ]] || { echo "FATAL: --version is required (e.g. v1.24.0)" >&2; exit 1; }
[[ -f "${RECIPE}" ]] || { echo "FATAL: recipe not found: ${RECIPE}" >&2; exit 1; }
command -v rattler-build >/dev/null 2>&1 || { echo "FATAL: rattler-build not found in PATH" >&2; exit 1; }

if [[ "${DRY_RUN}" -eq 0 ]]; then
  case "${REGISTRY}" in
    prefix)
      [[ -n "${PREFIX_API_KEY:-}" ]] || { echo "FATAL: PREFIX_API_KEY is required for --registry prefix" >&2; exit 1; }
      ;;
    anaconda)
      [[ -n "${ANACONDA_API_TOKEN:-}" ]] || { echo "FATAL: ANACONDA_API_TOKEN is required for --registry anaconda" >&2; exit 1; }
      ;;
    *)
      echo "FATAL: unsupported --registry '${REGISTRY}' (expected prefix|anaconda)" >&2
      exit 1
      ;;
  esac
fi

rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}"

PLATFORMS=(osx-arm64 osx-64 linux-64 linux-aarch64 win-64)
for plat in "${PLATFORMS[@]}"; do
  echo "[conda] building ${plat} (${VERSION})..."
  rattler-build build \
    --recipe "${RECIPE}" \
    --target-platform "${plat}" \
    --output-dir "${OUT_DIR}" \
    --test skip
done

shopt -s nullglob
PKGS=("${OUT_DIR}"/*/*.conda "${OUT_DIR}"/*/*.tar.bz2)
shopt -u nullglob
[[ ${#PKGS[@]} -gt 0 ]] || { echo "FATAL: no conda packages built in ${OUT_DIR}" >&2; exit 1; }

if [[ "${DRY_RUN}" -eq 1 ]]; then
  echo "[conda] dry-run complete (${#PKGS[@]} package(s)):"
  printf '  %s\n' "${PKGS[@]}"
  exit 0
fi

for pkg in "${PKGS[@]}"; do
  echo "[conda] uploading $(basename "${pkg}") to ${REGISTRY}/${CHANNEL}..."
  if [[ "${REGISTRY}" == "prefix" ]]; then
    rattler-build upload prefix --skip-existing -c "${CHANNEL}" --api-key "${PREFIX_API_KEY}" "${pkg}"
  else
    rattler-build upload anaconda -o "${CHANNEL}" --api-key "${ANACONDA_API_TOKEN}" "${pkg}"
  fi
done

echo "[conda] published ${#PKGS[@]} package(s) to ${REGISTRY}/${CHANNEL}"
