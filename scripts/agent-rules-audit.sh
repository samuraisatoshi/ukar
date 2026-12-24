#!/usr/bin/env sh
# Read-only audit of the agent instruction files. Usage: scripts/agent-rules-audit.sh [-global PATH] [-memory PATH] [-json]
# Exit 0: clean. Exit 1: a repeated sentence or a conflicting value. Exit 2: an error. Design: 12-Scope-Docs/CD-AGENT-RULES-SINGLE-SOURCE.md
set -eu
cd "$(dirname "$0")/.."
exec env GOFLAGS=-mod=mod go run ./cmd/agent-rules-audit -repo . "$@"
