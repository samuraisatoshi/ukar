# Configuration, Native Service, and Build Reference

This document holds the operational reference moved out of `README.md` so the landing page stays concise.

---

## Run `ukar-core` as a Native OS Service

`scripts/install-service.js` installs `ukar-core` as a managed background service with automatic restart:

```bash
node scripts/install-service.js --install     # install and start
node scripts/install-service.js --status      # show current state
node scripts/install-service.js --uninstall   # stop and remove
node scripts/install-service.js --print-env   # inspect resolved environment variables
```

| Platform | Mechanism | Config location |
| --- | --- | --- |
| macOS | `launchd` (`KeepAlive: true`, `RunAtLoad: true`) | `~/Library/LaunchAgents/dev.ukar.core.plist` |
| Linux | `systemd` user unit (`Restart=on-failure`) | `~/.config/systemd/user/ukar-core.service` |
| Windows | Task Scheduler (`RestartOnFailure`, logon trigger) | `%LOCALAPPDATA%\Ukar\ukar-core-task.xml` |

---

## Register MCP Servers Across Harnesses

Run `scripts/register-all.js` to register Ukar idempotently without writing a global `UKAR_WORKSPACE_ID`:

```bash
# Dry run first
node scripts/register-all.js --dry-run --harness all --transport http

# Apply across all supported harnesses
node scripts/register-all.js --harness all --transport http
```

- Supported harnesses: `claude`, `codex`, `antigravity`, `opencode`, `grok`, or `all`.
- Supported local zero-key providers: `none`, `magnitude`, or `ollama`.
- Optional official plugins (such as `parabok`): pass `--with-plugin parabok` (see [oracle-guides/external-plugins.md](oracle-guides/external-plugins.md)).

---

## Key Environment Variables

Starting in `v1.19.0`, AI providers and role models are configured declaratively in `config/ai-providers.yaml` rather than hardcoded in Go code.

| Variable | Default | Purpose |
| --- | --- | --- |
| `UKAR_ADDR` | `127.0.0.1:6583` | HTTP bind address |
| `UKAR_PG_DSN` | `postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable` | PostgreSQL + pgvector DSN |
| `UKAR_API_TOKEN` | _(empty)_ | Bearer token required for non-loopback binds and protected endpoints |
| `UKAR_AI_PROVIDERS_PATH` | `config/ai-providers.yaml` | Override path for declarative AI providers and role models |
| `UKAR_AI_PROVIDER` | _(from YAML)_ | Default AI provider override (`ollama`, `magnitude`, etc.) |
| `UKAR_ORACLE_GUIDES_PATH` | `<UKAR_DIR>/docs/oracle-guides` | Directory indexed by `POST /tools/oracle.reindex` |
| `TIPITI_BIN` | _(auto-discovered)_ | Explicit path to the `tipiti` binary for workspace export/import |
| `OLLAMA_URL` | _(empty)_ | Ollama base URL (for example `http://localhost:11434`) |
| `OLLAMA_EMBED_MODEL` | _(from YAML)_ | Embedding model override |
| `OLLAMA_REASONING_MODEL` | _(from YAML)_ | Local reasoning model override |
| `MAGNITUDE_URL` | _(empty)_ | Magnitude OpenAI-compatible URL (for example `http://127.0.0.1:10100/inference/v1`) |
| `MAGNITUDE_MODEL` | _(from YAML)_ | Default Magnitude model ID |
| `UKAR_SWARM_MAX_LOCAL` | `2` | Maximum concurrent local GPU swarm workers (`LocalPoolSemaphore`) |
| `UKAR_GROK_BINARY` | `grok` | Grok Build CLI binary path |
| `UKAR_ACP_TRANSPORT` | `stdio` | ACP transport mode (`stdio` default, `http` opt-in) |
| `VAULT_BASE_PATH` | _(empty)_ | Fallback vault root when workspace resolution does not set it |
| `HANDOFF_BASE_PATH` | _(empty)_ | Fallback handoff directory |

---

## Repository Layout

```text
cmd/ukar-core/      composition root and HTTP server
cmd/ukar-cli/       human-facing CLI (runbooks, plugins, providers, workspace export/import)
cmd/ukar-install/   cross-platform unattended installer wizard
cmd/ukar-migrate/   embedded PostgreSQL migrations
internal/domain/    pure entities, invariants, and ports (zero infra/app imports)
internal/app/       application use cases and orchestration
internal/infra/     adapters (Postgres, Tipiti/NFSv3, Ollama, Magnitude, HTTP, ACP, CLI, Cloud, Gateway)
ukar-mcp/           thin TypeScript MCP servers (split profiles + ukar-core-lean)
ukar-web/           Vite + Lit web console SPA (embedded into ukar-core)
spec/               formal Spock specifications
config/             ukar.yaml, ai-providers.yaml, external-plugins.yaml, templates
scripts/            packagers, service installer, governance hooks, multi-harness registrar
docs/               user guides, Wiki source pages, and Oracle guides (docs/oracle-guides/)
```

---

## Build and Package from Source

```bash
CGO_ENABLED=0 go build ./...                          # compile all Go packages
make build-web && make build                          # build SPA and host binary -> dist/ukar-core
bash scripts/package.sh --version vX.Y.Z              # build all 5 OS archives + harnesses + SHA256SUMS
bash scripts/release-vuln-gate.sh dist/release        # toolchain + govulncheck binary scan
```

See [Distribution.md](Distribution.md) for Homebrew tap updates, checksum verification, and release workflow details.
