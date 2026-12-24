# UKAR core — container distribution (build/run with either Docker or Podman;
# no engine-specific syntax used, so this stays OCI-portable).
#
# Build from the repo root (needs go.mod/go.sum + cmd/ + internal/ in context):
#   docker build -f packaging/docker/Dockerfile -t ukar-core:local .
#   podman build -f packaging/docker/Dockerfile -t ukar-core:local .
#
# TLA+ model checking is NOT available in this image (needs a bundled JRE,
# see scripts/install-*.sh) — use a native install if you need formal-spec
# verification. Everything else ukar-core does works the same.

FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# -mod=mod is the canonical build mode for this repo (vendor/ may be stale —
# see memory ukar-vendor-build-mod-mod); go.sum still pins exact versions.
RUN CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags="-s -w" -o /out/ukar-core ./cmd/ukar-core

FROM alpine:3.20
# git is a hard runtime dependency, not build-only: vaultgit.NewGitBackupCommitter
# (internal/infra/vaultgit) shells out to `git rev-parse --show-toplevel` /
# `git commit` for vault_compress's backup-before-overwrite safety net — its
# absence is a FATAL os.Exit(1) at boot (register_infra.go), not a soft skip.
RUN apk add --no-cache ca-certificates tzdata git
WORKDIR /app
COPY --from=builder /out/ukar-core ./ukar-core
COPY packaging/docker/entrypoint.sh ./entrypoint.sh
RUN chmod +x ./entrypoint.sh
# Baked-in UKAR assets (small, ~1.6MB total) — same content scripts/package.sh
# ships in the tarball distribution. config/icg-templates seeds via a
# CWD-relative default (register_icg.go) that resolves here since WORKDIR=/app;
# oracle guides populate UKAR_ORACLE_GUIDES_PATH below instead of an empty dir.
COPY config ./config
COPY docs/oracle-guides ./docs/oracle-guides

# Container-mode defaults — differ from the native start-ukar.sh defaults
# because the process must bind 0.0.0.0 to be reachable via a published port
# (127.0.0.1 inside the container is not the same loopback as the host's).
# ukar-core itself REFUSES to start on a non-loopback bind without
# UKAR_API_TOKEN set (internal/infra/httpapi loopback guard) — always pass one
# via docker-compose.yml/.env, never bake a token into the image.
ENV UKAR_ADDR=0.0.0.0:6583
ENV FILE_BASE_PATH=/app/workspace
ENV REPO_ROOT=/app/workspace
ENV UKAR_ANALYZE_BASE=/app/workspace
ENV UKAR_AGENTS_PATH=/app/workspace/ukar-agents.yaml
ENV VAULT_BASE_PATH=/app/data/vault
ENV HANDOFF_BASE_PATH=/app/data/handoffs
ENV WORKTREE_BASE_PATH=/app/data/worktrees
ENV GRADLE_BASE_PATH=/app/data/gradle
ENV UKAR_ORACLE_GUIDES_PATH=/app/docs/oracle-guides

RUN mkdir -p /app/workspace /app/data/vault /app/data/handoffs /app/data/worktrees /app/data/gradle

EXPOSE 6583
ENTRYPOINT ["./entrypoint.sh"]
