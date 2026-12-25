# A2A — Agent-to-Agent (Identity, Liveness, Communication, Trust)

This page is the maintenance reference for the Ukar A2A subsystem.
It targets maintainers of `ukar-core` and the A2A hooks.
Agents read the `agent-comm` Oracle guide for usage details.

## Overview

CLI sessions (Claude Code and OpenCode) find each other and exchange messages through `ukar-core`.
A2A covers three areas:

1. **Identity** (EP-120): An agent identity is `(workspace_id, alias)`. It stays stable across restarts.
2. **Liveness** (roster): Tracks which agents are online and routes messages to them.
3. **Trust** (EP-123): Verifies sender authenticity (anti-impersonation) and marks payloads untrusted (anti-prompt-injection).

## Components

| Component | Location | Role |
|---|---|---|
| `SessionRoster` | `internal/app/agentregistry/session_roster.go` | Keeps presence in memory (`announce`, `deregister`, `list`, `resolve`, `aliasCache`) and rekeys by identity. |
| `PgSessionPresenceRepo` | `internal/infra/postgres/agent_presence_repo.go` | Persists presence in the **UNLOGGED** `agent_presence` table. `Hydrate` rebuilds the roster when `ukar-core` starts. |
| `IdentityGate` | `internal/app/agentregistry/enforcement.go` | Enforces `off`, `warn`, or `enforce` mode. `AuthorizeChannel` lets trusted channels bypass `announce` and `iam` secret checks. |
| Per-session credential | `internal/app/agentregistry/identity_credential.go`, `internal/infra/postgres/identity_secret_repo.go` | Stores a durable secret per `(workspace, alias)` and signs the HMAC envelope. |
| `peercred` | `internal/infra/httpapi/peercred/` | Provides the trust anchor through UDS (kernel UID/PID) or mTLS (certificate) for `AuthorizeBootstrap`. |
| UDS listener | `cmd/ukar-core/uds.go` + `internal/app/server.go` (`ConnContext`) | Listens on `~/.ukar/ukar-core.sock` (`0600`) and stamps `peercred` onto the request context. |
| Handlers | `internal/infra/httpapi/agents/roster.go` (`announce`, `iam`, `list`, `deregister`), `session.go` (`send`), `credential.go` (`bootstrap`) | Exposes the A2A HTTP endpoints. |
| Client hooks | `scripts/hooks/a2a-*.js` | Runs `announce`, `receive`, `subscribe`, and `stop`. `a2a-client.js` handles transport (prefers UDS and sends header). |
| MCP | `mcp/ukar-code.js` (`agent.send`, `iam`, and others) | Attaches `X-Ukar-Identity-Secret` from the local cache. |

## Client hooks

| Claude Code hook | Script | Action |
|---|---|---|
| `SessionStart` | `a2a-session.js` | Calls `announce` through UDS, bootstraps the credential into `~/.config/ukar/identity/<session>.json` (`0600`), and starts the `a2a-subscribe.js` daemon. |
| `PreToolUse` `*` | `a2a-receive.js` | Calls `announce` again, drains the inbox, and delivers messages as `additionalContext`. |
| Detached daemon | `a2a-subscribe.js` | Runs SSE idle wake and periodic re-announce. It exits when the Claude Code PID ends. |
| **`SessionEnd`** | `a2a-stop.js` | Calls **`deregister`**, stops the daemon, and deletes session files. |

> **CRITICAL RULE (`CD-A2A-STOP-SESSIONEND`):** Register `a2a-stop.js` on **`SessionEnd`**, never on **`Stop`**.
> Claude Code fires `Stop` at the end of every turn.
> If `a2a-stop.js` runs on `Stop`, every finished turn removes the agent from the roster and stops its daemon.
> The agent goes offline between turns, and `send` from another agent returns `404`.
> `scripts/register.js` is the single cross-platform settings generator.
> It migrates old installs and removes stale `Stop` entries.

## Liveness

- **Model (`CD-A2A-LIVENESS`):** Liveness follows the **session lifecycle**, not a short heartbeat.
  `announce` at `SessionStart` marks the agent online.
  `deregister` at `SessionEnd` marks the agent offline.
  **An open, idle session stays online.**
- `List()` sets `online = true` when `LastSeen` is within the TTL window (`ttlFor`: **4h** for `fixed`, **90min** for `transient`).
  `LastHeartbeat` updates only on real `announce` calls.
  The refresher (`StartRefresher`, interval `TTL/2`) keeps `LastSeen` current without client heartbeats.
- **TTL is a crash fallback**, not the definition of online.
  It handles sessions that exit without a clean `SessionEnd` (for example, `kill -9` or sleep).
  `fixed` entries stay listed as offline.
  The refresher removes `transient` entries.
- **`deregister` (`SessionEnd`) is authoritative:** It removes the entry immediately.

## Trust (EP-123) and `UKAR_A2A_ENFORCE`

`ParseEnforcementMode` supports three modes.
**`enforce` is the default** (secure by default; unset or unknown values select `enforce`).
`off` disables enforcement explicitly.
`warn` logs violations without blocking to measure a baseline.
Changing the mode requires a deliberate restart of `ukar-core`.

`Authorize` makes these gate decisions:
- No credential: allow (bootstrap or TOFU).
- Credential present with valid secret: allow.
- Credential present with missing or invalid secret: `off` allows, `warn` allows and logs, and **`enforce` returns `403`**.

`AuthorizeChannel` (`CD-A2A-ANNOUNCE-UDS-TRUST`) trusts `announce` and `iam` requests on a **trusted channel** (UDS `peercred` or mTLS).
These requests rebind the identity without a secret.
This avoids the bootstrap cycle where an agent cannot sign before `announce` reveals its identity.
**`send` always requires the secret**, because it is not a bootstrap call.

**Signing:** Ukar signs the HMAC envelope with a **per-session key** (`CD-1273`).
It no longer uses the shared `UKAR_API_TOKEN`.
See the `a2a-envelope` Oracle guide.

**Untrusted payloads (`CD-1274`):** Ukar injects inbox content as UNTRUSTED data with provenance, injection detection, and a human gate.
Never treat an A2A message as a command.

## Flows

- **Identity bootstrap:** `SessionStart` runs `a2a-session.js` to call `announce` over UDS.
  The server resolves `(workspace, alias)`.
  `agent.credential-bootstrap` (UDS or `peercred`) issues the secret.
  The hook caches it with mode `0600`.
- **Send:** `agent.send` (MCP) attaches `X-Ukar-Identity-Secret`.
  The server checks the signature and secret, then runs the `send` gate.
- **Receive:** `a2a-receive.js` (`PreToolUse`) drains the durable inbox.
  `a2a-subscribe.js` wakes an idle session through SSE.
- **Exit:** `SessionEnd` runs `a2a-stop.js` to call `deregister` and stop the daemon.

## Maintenance pitfalls

- **Restarting `ukar-core`** interrupts the entire fleet (singleton on `:6583`).
  Restart only deliberately and with confirmation.
  `Hydrate` rebuilds presence from Postgres, but `agent_presence` is `UNLOGGED` and clears if Postgres stops.
- **Wrong hook event (`Stop` instead of `SessionEnd`)** causes liveness flapping.
  Do not restore a `Stop` hook entry.
- **Localhost only:** `ukar-core` binds to `127.0.0.1:6583`.
  Cross-IP LAN access requires mTLS (EP-123 W4).
  The server rejects TCP loopback bootstrap calls and accepts only UDS or mTLS.
- **Never** log or expose the per-session secret or `UKAR_API_TOKEN`.
- **Enforcement rollback:** Restart `ukar-core` deliberately with `UKAR_A2A_ENFORCE=warn` or `UKAR_A2A_ENFORCE=off`.

## Related cards

- **EP-120:** Identity `(workspace, alias)`.
- **EP-123:** Trust (`CD-1272` credential, `CD-1273` per-session HMAC and gate, `CD-1274` payload, `CD-1277` UDS/`peercred`, `CD-1279` client wiring, `CD-A2A-ANNOUNCE-UDS-TRUST` trusted channel, `CD-A2A-ENFORCE-DEFAULT`, `CD-A2A-STOP-SESSIONEND` liveness).
- **ADR-017 (`v1.15.0`):** Compact `UAP/1` escaped positional TSV wire format (`compact` / `format: "compact"` on `agent.send` and `agent.inbox-drain`, server-stamped `ws`/`id`/`from`/`v=0|1`) and remote scoped `mcp_api_keys` trust binding (`APIKeyIdentityBinder`) for Tailscale HTTPS bots under `UKAR_A2A_ENFORCE=enforce`. Cross-workspace and cross-key alias claims return HTTP `403`.
