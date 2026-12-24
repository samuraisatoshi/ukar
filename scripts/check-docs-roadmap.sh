#!/usr/bin/env bash
#
# check-docs-roadmap.sh — docs-conformance guard for CD-098 / EP-010.
#
# Fails (exit 1) when docs/Roadmap.md still describes a domain-map service as
# "Next" / "in progress" / "not started" even though its implementation file
# already exists in internal/app/domainmap/. Also fails if the known-stale
# string "domain-map W1 done (6/13)" is still present.
#
# Pure grep-based; no build dependency. Run from anywhere (resolves repo root
# relative to this script).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

ROADMAP="${REPO_ROOT}/docs/Roadmap.md"
DOMAINMAP_DIR="${REPO_ROOT}/internal/app/domainmap"

if [[ ! -f "${ROADMAP}" ]]; then
  echo "FAIL: roadmap not found at ${ROADMAP}" >&2
  exit 1
fi

errors=0

# Services to cross-check: <name>_service.go  <->  roadmap wording.
services=(query impact conformance report)

# Stale-status phrases that must NOT co-occur with an implemented service name.
stale_re='[Nn]ext|in progress|in-progress|not started|not-started|not yet'

for svc in "${services[@]}"; do
  impl="${DOMAINMAP_DIR}/${svc}_service.go"
  if [[ -f "${impl}" ]]; then
    # Service is implemented — the roadmap must not put it on a "next/todo" line.
    if grep -niE "${stale_re}" "${ROADMAP}" | grep -iqw "${svc}"; then
      echo "FAIL: ${svc}_service.go exists but docs/Roadmap.md still lists '${svc}' as next/in-progress:" >&2
      grep -niE "${stale_re}" "${ROADMAP}" | grep -iw "${svc}" >&2 || true
      errors=$((errors + 1))
    fi
  fi
done

# Known-stale literal string must be gone.
if grep -qF 'domain-map W1 done (6/13)' "${ROADMAP}"; then
  echo "FAIL: stale string 'domain-map W1 done (6/13)' still present in docs/Roadmap.md" >&2
  errors=$((errors + 1))
fi

if [[ "${errors}" -ne 0 ]]; then
  echo "check-docs-roadmap: ${errors} conformance issue(s) found." >&2
  exit 1
fi

echo "PASS: docs/Roadmap.md is consistent with internal/app/domainmap/ services."
