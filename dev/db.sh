#!/usr/bin/env bash
# Local Postgres+pgvector runtime for ukar-core. For now "local = production"
# (UKAR is a local MCP). Uses a persistent named volume so data survives
# container restarts. No compose dependency — plain podman.
set -euo pipefail

CTR=ukar-postgres
VOL=ukar-pgdata
IMG="${UKAR_PG_IMAGE:-pgvector/pgvector:pg17}"
PORT="${UKAR_PG_PORT:-5432}"

wait_ready() {
  for _ in $(seq 1 60); do
    podman exec "$CTR" pg_isready -U ukar -d ukar >/dev/null 2>&1 && return 0
  done
  echo "ukar-postgres did not become ready" >&2
  return 1
}

case "${1:-}" in
  up)
    podman volume inspect "$VOL" >/dev/null 2>&1 || podman volume create "$VOL" >/dev/null
    if podman container exists "$CTR"; then
      podman start "$CTR" >/dev/null
    else
      podman run -d --name "$CTR" \
        -e POSTGRES_DB=ukar -e POSTGRES_USER=ukar -e POSTGRES_PASSWORD=ukar \
        -p "${PORT}:5432" \
        -v "${VOL}:/var/lib/postgresql/data" \
        "$IMG" >/dev/null
    fi
    wait_ready
    echo "ukar-postgres up on :${PORT} (volume ${VOL})"
    ;;
  down)
    podman rm -f "$CTR" >/dev/null 2>&1 || true
    echo "ukar-postgres container removed (volume ${VOL} kept)"
    ;;
  reset)
    podman rm -f "$CTR" >/dev/null 2>&1 || true
    podman volume rm "$VOL" >/dev/null 2>&1 || true
    echo "ukar-postgres container + volume ${VOL} removed (DESTRUCTIVE)"
    ;;
  *)
    echo "usage: $0 {up|down|reset}" >&2
    exit 2
    ;;
esac
