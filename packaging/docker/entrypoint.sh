#!/bin/sh
# vaultgit.NewGitBackupCommitter (internal/infra/vaultgit) requires
# VAULT_BASE_PATH to be inside a git working tree (`git rev-parse
# --show-toplevel`) — true by construction on a native install (the vault
# lives under the repo checkout) but not for a fresh container volume.
# Idempotent: only inits once, persists on the named volume across restarts.
set -e

if [ ! -d "${VAULT_BASE_PATH}/.git" ]; then
  git init --quiet "${VAULT_BASE_PATH}"
  git -C "${VAULT_BASE_PATH}" config user.email "ukar-core@container.local"
  git -C "${VAULT_BASE_PATH}" config user.name "ukar-core"
fi

exec /app/ukar-core
