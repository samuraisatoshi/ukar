# ukar-mcp

Thin MCP (Model Context Protocol) server for the Ukar platform.

Forwards tool calls from MCP clients (Claude Code, OpenCode) to a running
**ukar-core** Go server via HTTP. Zero business logic.

**75 tools** total: 21 domain-map (`domainmap.*`) + 2 RAG (`rag.*`) + 19 IaC
(`iac.*`) + 33 deploy (`deploy.*`).

## Multi-MCP profiles (EP-005)

Instead of one server exposing all 75 tools, run **focused servers** so the LLM
picks from a smaller, domain-coherent set. All attach to the same ukar-core
(`UKAR_CORE_URL`); choose by binary:

| Profile | Binary | Server name | Tools | Count |
|---|---|---|---|---|
| code | `ukar-code` (`dist/index-code.js`) | `ukar-code` | `domainmap.*` | 21 |
| infra | `ukar-infra` (`dist/index-infra.js`) | `ukar-infra` | `iac.*` + `deploy.*` | 52 |
| data | `ukar-data` (`dist/index-data.js`) | `ukar-data` | `rag.*` | 2 |
| all | `ukar-mcp` (`dist/index.js`) | `ukar-mcp` | everything | 75 |

The `all` binary also honours `UKAR_MCP_PROFILE=code|infra|data` to scope itself
without a dedicated bin. Register only the profiles a given workspace needs (e.g.
`ukar-code` for app repos, `ukar-infra` for platform repos). See `examples/mcp.json`
for a three-server config and [/Multi-MCP](../docs/Multi-MCP.md) for routing
guidance.

---

## Prerequisites

1. **Node.js ≥ 20** (`node --version`)
2. A running **ukar-core** instance — see below.

### Start ukar-core

ukar-mcp attaches to an already-running ukar-core. It never starts the core itself
(the core requires Postgres + Ollama; missing dependencies → fail-fast, not
silent hang).

```bash
# 1. Start Postgres + pgvector
make db-up

# 2. Apply migrations
make db-migrate

# 3. Start Ollama (for embedding)
ollama serve &
ollama pull embeddinggemma

# 4. Run ukar-core (listens on :8080 by default)
go run ./cmd/ukar-core
```

---

## Build

```bash
cd ukar-mcp
npm install
npm run build   # tsc strict → dist/
```

---

## Run

```bash
# All tools (back-compat), connects to http://localhost:8080
node dist/index.js

# Focused profiles
node dist/index-code.js     # ukar-code  — domain-map
node dist/index-infra.js    # ukar-infra — iac + deploy
node dist/index-data.js     # ukar-data  — rag

# Custom core URL (any binary)
UKAR_CORE_URL=http://my-server:8080 node dist/index.js
# Or scope the all-binary by env
UKAR_MCP_PROFILE=infra node dist/index.js
```

ukar-mcp prints a warning to stderr if ukar-core is unreachable at startup but
**does not crash** — tools will return error results until the core is available.

---

## Test

```bash
npm test   # vitest: unit + in-process e2e (node:http stub, no DB/Ollama)
```

---

## Register in Claude Code

Copy `examples/mcp.json` to your project root as `.mcp.json`, replacing
`<ABS_PATH>` with the absolute path to this directory:

```json
{
  "mcpServers": {
    "ukar": {
      "command": "node",
      "args": ["/absolute/path/to/ukar-mcp/dist/index.js"],
      "env": {
        "UKAR_CORE_URL": "http://localhost:8080"
      }
    }
  }
}
```

Then reload Claude Code. For the multi-MCP split, register `ukar-code` /
`ukar-infra` / `ukar-data` instead (point each `args` at the matching
`dist/index-*.js`) — see `examples/mcp.json`.

## Register in Claude Code / OpenCode (automatic)

The cross-platform installer wires this for you — no manual MCP config needed.
Run `scripts/install-macos.sh` (or `install-linux.sh` / `install.ps1`) with
`--yes` (or `UKAR_ASSUME_YES=1`) for a zero-touch install; it registers the Ukar
MCP servers in **both** Claude Code (`~/.claude/settings.json`) and OpenCode
(`~/.config/opencode/opencode.json`). Pick the target with
`--cli claude|opencode|both` (default `both`). The session's **workspace is bound
to its launch folder** (cwd → `X-Ukar-Workspace`), so open the session in the
project directory you want to operate on.

Manual OpenCode config (only if not using the installer) — note opencode's schema
is a top-level `mcp` map of `local` servers:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "ukar-kanban": {
      "type": "local",
      "command": ["node", "/abs/path/to/ukar-mcp/dist/index-kanban.js"],
      "environment": { "UKAR_CORE_URL": "http://127.0.0.1:6583" },
      "enabled": true
    }
  }
}
```


---

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `WARNING: ukar-core is not reachable` at startup | ukar-core not running or wrong URL | Start ukar-core (`go run ./cmd/ukar-core`); check `UKAR_CORE_URL` |
| Tool returns `network error connecting to ukar-core: …` | ukar-core stopped after startup | Restart ukar-core |
| Tool returns `not supported by this ukar-core installation` | `domainmap.federate` always returns 501 | Expected; federation not yet implemented |
| Tool returns `conflict (HTTP 409): type-check …` | `domainmap.implementors` requires type_check mode | Re-run `domainmap.analyze` with `mode: "type_check"` first |
| Build error: `Cannot find module '…'` | `node_modules` missing | Run `npm install` in `ukar-mcp/` |

---

## Architecture

```
MCP client (Claude Code / OpenCode)
        ↕ stdio JSON-RPC
    ukar-mcp  ← this package
        ↕ HTTP JSON  (UKAR_CORE_URL)
    ukar-core (Go, port 8080)
        ↕
    Postgres + Ollama
```

All credentials (Postgres DSN, Ollama URL) live in ukar-core's environment.
ukar-mcp only sees `UKAR_CORE_URL`. No secrets in the MCP layer.
