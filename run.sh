#!/usr/bin/env bash
set -euo pipefail
# run.sh — instala LSP servers se necessário, depois sobe o servidor UKAR via dev/run.sh
bash "$(dirname "$0")/scripts/install-lsp-servers.sh" || true
exec bash "$(dirname "$0")/dev/run.sh"
