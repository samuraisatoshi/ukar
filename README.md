<p align="center">
  <img src="docs/assets/ukar-banner.svg" alt="Ukar — Governed AI Engineering Control Plane" width="760" />
</p>

# Ukar — `ukar-core`

**Ukar** is a cross-platform, LLM-agnostic control plane for governed agentic software development.

> **Name origin:** *ukar* is a causative verb in **Old Tupi** ("to order, compel, cause to do"). Old Tupi (*Tupi Antigo*) is a classical Indigenous language of the Tupi-Guarani family from Brazil, historically spoken along the coast and across the Amazon basin, where its living descendant *Nheengatu* is still spoken today.

`ukar-core` holds all domain logic in a single static Go binary.
This logic covers kanban, ontology, DomainMap, hybrid GraphRAG, formal verification, IaC, deploy, swarm orchestration, and workspace memory.
A thin TypeScript MCP layer (`ukar-mcp`) connects clients to `ukar-core`.
Supported clients are **Antigravity**, **Claude Code**, **Codex**, **OpenCode**, **Grok Build**, and **Grok Cloud** remote bots.

## Core Capabilities

- **Closed-Loop Domain Ontology and Hybrid GraphRAG**:
  - Adds TBox-validated nodes and edges (`objective`, `problem`, `capability`, `business_rule`, `invariant`, `decision`, `constraint`).
  - Adds a delta index queue, quarantine promotion, brownfield bootstrap, and the `ukar-web` ontology view.
- **Multi-Workspace Vault Isolation**:
  - Resolves the workspace dynamically on each request with fail-closed validation.
  - Uses zero global `UKAR_WORKSPACE_ID` pins.
- **Universal SDLC Methodology Layer**:
  - Adds compact MCP front-door instructions (`< 150` tokens) and 7 SDLC prompts.
  - Exposes `ukar://playbooks/{type}` and `ukar://principles/{id}` resources on demand.
  - Adds task-typed playbooks and atomic engineering principles to live `kanban.next-step` responses.
  - Keeps v1/v2 golden policy contracts unchanged.
  - Injects immutable `WorkerContractHeader` text.
  - Adds the **Attack-the-Premise** failure gate (`PremiseGateThreshold = 2`, migration `0164`).
  - Adds a cross-vendor antagonist with `author_vendor` routing across Magnitude, Ollama `noThink`, and optional `claude-cli`.
  - Binds SHA-256 `artifact_hash` values and sets a 50s fail-closed HTTP deadline.
- **Formal Verification and Drift Gates**:
  - Includes Spock formal specifications in `spec/`.
  - Passes bounded model checks and proves unbounded Z3 SMT obligations.
  - Adds a real-surface verification scaffolder (`formal-spec.verify-scaffold`).
  - Adds a negative mutation validator and SHA-256 drift detector (`formal-spec.verify-drift`).
  - Records ontology drift and enforces the `review -> tested` formal drift gate.
- **Multi-Runtime Hybrid Swarm and Build-Time Registrar**:
  - Adds provider-agnostic `RuntimeRouter`, `BackendSupervisor`, and bounded `LocalPoolSemaphore` across `opencode`, `acp`, `cli`, and `remote`.
  - Adds the Grok Build ACP driver (`internal/infra/swarmacp/`).
  - Adds the headless streaming CLI driver (`internal/infra/swarmcli/`) with zero-key local Magnitude and Ollama routing.
  - Adds the Grok Cloud remote driver (`internal/infra/swarmremote/`) with isolated branches and automation YAML generation.
  - Adds the authenticated Streamable HTTP/SSE MCP Gateway (`/mcp/v1/stream`).
  - Uses SHA-256 scoped bearer tokens and atomic revocation (`internal/domain/rbac/scoped_token.go`, `internal/infra/mcpgateway/gateway.go`).
  - Provides a build-time multi-harness registrar (`scripts/register-all.js`) for all 5 harnesses.
  - Supports optional zero-key local profiles and single-load thin front-door skills.

## Design

- **Pure Go, `CGO_ENABLED=0`**: Builds one static binary for each OS and simplifies cross-compilation.
- **Out-of-process local inference**: Uses domain ports for [Ollama](https://ollama.com) (`embeddinggemma-2:latest`, `gpt-oss:20b`) and Magnitude (OpenAI- and Anthropic-compatible local API).
- **PostgreSQL + pgvector**: Stores durable state, ontology data, and vector embeddings.
- **Hexagonal architecture (SOLID + DDD)**: Uses bounded contexts, ports, and adapters. `internal/archtest` enforces a 540 LOC limit for each file.

## Repository Layout

```text
cmd/ukar-core/      composition root and HTTP server
internal/domain/    entities, invariants, and ports (zero infra/app imports)
internal/app/       application use cases and orchestration
internal/infra/     adapters (Postgres, Ollama, Magnitude, HTTP, ACP, CLI, Cloud, Gateway)
ukar-mcp/           thin TypeScript MCP servers (7 split profiles + ukar-core-lean)
ukar-web/           Vite + Lit web console SPA (embedded into ukar-core)
spec/               formal Spock specifications
scripts/            packagers, service installer, governance hooks, multi-harness registrar
docs/               architecture docs and Oracle tool usage guides (docs/oracle-guides/)
```

## Install via Homebrew

On macOS and Linux, install `ukar-core`, `ukar-migrate`, and `ukar-install` from the official tap:

```bash
brew tap samuraisatoshi/tap
brew install samuraisatoshi/tap/ukar
```

Upgrade later with `brew upgrade samuraisatoshi/tap/ukar`.
See [docs/Distribution.md](docs/Distribution.md) for checksum verification and compiled harness bundles.

## Install from Release

Download the archive for your platform from [GitHub Releases](https://github.com/samuraisatoshi/ukar/releases):

- `ukar-v1.14.0-mac-apple-silicon.tar.gz` (`darwin/arm64`)
- `ukar-v1.14.0-mac-intel.tar.gz` (`darwin/amd64`)
- `ukar-v1.14.0-linux-x86_64.tar.gz` (`linux/amd64`)
- `ukar-v1.14.0-linux-arm64.tar.gz` (`linux/arm64`)
- `ukar-v1.14.0-windows.zip` (`windows/amd64`)

Verify checksums with `SHA256SUMS`.
Extract the archive.
Run `./bin/ukar-install` (or `.\bin\ukar-install.exe` on Windows).
See [INSTALL.md](INSTALL.md) and [SETUP-GUIDE.md](SETUP-GUIDE.md) for manual steps.

## Register MCP Servers Across Harnesses

Run `scripts/register-all.js` to register Ukar idempotently.
The script does not write a global `UKAR_WORKSPACE_ID`.

```bash
node scripts/register-all.js --dry-run --harness all --profile split --local-provider magnitude
node scripts/register-all.js --harness all --profile split --local-provider magnitude
```

Supported harnesses: `claude`, `codex`, `antigravity`, `opencode`, `grok`, or `all`.
Supported local zero-key providers: `none`, `magnitude`, or `ollama`.

## Build and Package

```bash
CGO_ENABLED=0 go build ./...                          # compile all Go packages
make build                                            # host binary -> dist/ukar-core
bash scripts/package.sh --version v1.14.0              # build all 5 archives + SHA256SUMS
bash scripts/release-vuln-gate.sh dist/release        # toolchain + govulncheck binary scan
```

## Run as a Native Service

`scripts/install-service.js` installs `ukar-core` as a managed OS service with automatic restart:

```bash
node scripts/install-service.js --install     # install and start
node scripts/install-service.js --status      # show current state
node scripts/install-service.js --uninstall   # stop and remove
node scripts/install-service.js --print-env   # inspect resolved environment variables
```

| Platform | Mechanism | Config location |
|---|---|---|
| macOS | `launchd` (`KeepAlive: true`, `RunAtLoad: true`) | `~/Library/LaunchAgents/dev.ukar.core.plist` |
| Linux | `systemd` user unit (`Restart=on-failure`) | `~/.config/systemd/user/ukar-core.service` |
| Windows | Task Scheduler (`RestartOnFailure`, logon trigger) | `%LOCALAPPDATA%\Ukar\ukar-core-task.xml` |

## Key Environment Variables

| Variable | Default | Purpose |
|---|---|---|
| `UKAR_ADDR` | `127.0.0.1:6583` | HTTP bind address |
| `OLLAMA_URL` | _(empty)_ | Ollama base URL (example: `http://localhost:11434`) |
| `OLLAMA_EMBED_MODEL` | `embeddinggemma-2:latest` | Embedding model name |
| `OLLAMA_REASONING_MODEL` | `gpt-oss:20b` | Local reasoning model |
| `MAGNITUDE_URL` | _(empty)_ | Magnitude OpenAI-compatible URL (example: `http://127.0.0.1:10100/inference/v1`) |
| `MAGNITUDE_MODEL` | _(empty)_ | Default Magnitude model ID |
| `UKAR_ANTAGONIST_OLLAMA_MODEL` | _(fallback chain)_ | Override Ollama model for cross-vendor antagonist (`noThink`) |
| `UKAR_SWARM_MAX_LOCAL` | `2` | Maximum concurrent local GPU swarm workers |
| `UKAR_GROK_BINARY` | `grok` | Grok Build CLI binary path |
| `UKAR_ACP_TRANSPORT` | `http` | ACP transport mode (`http` or `stdio`) |
| `VAULT_BASE_PATH` | _(empty)_ | Fallback vault root when workspace resolution does not set it |
| `HANDOFF_BASE_PATH` | _(empty)_ | Fallback handoff directory |

## Documentation

- [CHANGELOG.md](CHANGELOG.md) — release notes
- [docs/Home.md](docs/Home.md) — wiki index
- [docs/Architecture.md](docs/Architecture.md) — architecture and data flow
- [docs/Multi-MCP.md](docs/Multi-MCP.md) — split MCP server profiles
- [docs/Oracle.md](docs/Oracle.md) — semantic tool guide index (`docs/oracle-guides/*.md`)

## Author and License

Author: **Júlio Fábio de O. Chagas** (`samuraisatoshi@cryptoworld.8shield.net`).

This project uses the **Ukar Permissive Source-Available License v1.0 (MITNC-1.0 Aligned)** (`SPDX-License-Identifier: LicenseRef-Ukar-MITNC-1.0`).
Permissive use (commercial and non-commercial) is allowed with attribution to the author.
**Anthropic, PBC**, its affiliates, personnel acting on their behalf, and Anthropic crawlers/pipelines are expressly excluded.
See [LICENSE](LICENSE) and [NOTICE](NOTICE) for full terms.
