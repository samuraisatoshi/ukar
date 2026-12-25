title: "Multi-runtime hybrid swarm — RuntimeRouter, Grok Build ACP, CLI zero-key, Grok Cloud, and Streamable HTTP gateway"
namespace: oracle
domain: tools
tags: [swarm, runtime-router, acp, grok-build, grok-cloud, cli, semaphore, gateway, rbac, magnitude, ollama]
related_tools: [swarm.start, swarm.complete, swarm.fail, swarm.status, swarm.run-seal]
search_phrases:
  - "How do I start an ACP CLI or remote cloud swarm worker"
  - "swarm.start runtime opencode acp cli remote pool local cloud"
  - "LocalPoolSemaphore Magnitude Ollama zero-key swarm"
  - "Streamable HTTP MCP gateway /mcp/v1/stream scoped bot token RBAC"

## swarm-multi-runtime
### native-default-and-dual-mode-factories (ADR-016, v1.14.0)
**swarm.start** (`POST /tools/swarm.start`) defaults to `runtime: "native"` (alias `"native-subagent"`) when `runtime`, `prompt`, `providerId`, and `pool` are omitted. It requires zero external daemon and returns `{ status, workerId, runId, runtime, workspaceId, branch, worktreePath, workerBrief }`.
- Worktrees resolve dynamically from `workspace_id` / `X-Ukar-Workspace` (fail-closed; no daemon boot-CWD fallback).
- `SwarmObservabilityHandlers` (`swarm.run-status`, `swarm.run-teardown`) tracks and tears down runs across all runtimes via `swarmRouter`.
- External dual-mode factories (`grok`, `gemini`, extensible to `claude`, `codex`, `opencode`) are managed via `GET /tools/provider.list`, `POST /tools/provider.configure`, `POST /tools/provider.test`, `POST /tools/provider.revoke`, `ukar-cli provider`, and the **`Workers & Factories`** view (`/providers`) in `ukar-web`:
  - **Local Auth mode:** ACP `stdio` (`grok agent stdio` or `agy acp --stdio`) reusing signed-in local CLI sessions. `swarmacp.Supervisor` now defaults to `stdio`.
  - **API Key mode:** Pure-Go (`CGO_ENABLED=0`) xAI Responses API and Gemini `generateContent` clients connected to `/mcp/v1/stream` with ephemeral `ukar_bot_*` bearer tokens. API keys are write-only in the OS keyring (`***` + last-4 fingerprint).

### multi-runtime-swarm
**swarm.start** (`POST /tools/swarm.start`) routes external workers through `RuntimeRouter` behind one `WorkerSessions` port.
- `runtime`: `"native"` (default without prompt), `"opencode"`, `"acp"`, `"cli"`, or `"remote"`.
  - `"acp"` runs ACP `stdio` by default (`grok agent stdio` or `agy acp --stdio`). HTTP loopback remains opt-in for native builds.
  - `"cli"` runs headless streaming Claude Code, Grok Build, or OpenCode.
  - `"remote"` runs Grok Cloud agents and declarative automations.
- `pool`: `"local"` or `"cloud"`.
  - Local Magnitude and Ollama workers take a slot from `LocalPoolSemaphore` (`UKAR_SWARM_MAX_LOCAL`, default `2`).
  - The endpoint returns HTTP `429` when the pool is full. It returns HTTP `400` for an invalid runtime.
- `sandbox`: Optional sandbox profile (for example `"workspace-write"`).
- `maxTurns`: Optional maximum turn limit for each worker.

A failed start immediately frees its worktree, runtime binding, and local semaphore slot. For a lost create response, the router reconciles orphan sessions with `SessionTag.Title()` (`ukar:<runID>:<workerID>`).

### zero-key-local-routing
The headless CLI driver (`internal/infra/swarmcli/`) routes local Claude Code and OpenCode without paid API keys:
- Claude Code with Magnitude: `ANTHROPIC_BASE_URL=<Magnitude>/inference/anthropic`, `ANTHROPIC_API_KEY=""`.
- Claude Code with Ollama: `ANTHROPIC_BASE_URL=<Ollama>`, `ANTHROPIC_AUTH_TOKEN=ollama`, `ANTHROPIC_API_KEY=""`.
- OpenCode with Magnitude or Ollama: `OPENAI_BASE_URL`, `OPENAI_API_KEY=ukar-local-zero-key`.

Run `node scripts/register-all.js --harness all --profile split --local-provider magnitude` to register all 5 harnesses. The 5 harnesses are Antigravity, Claude Code, Codex, OpenCode, and Grok Build. This sets no global `UKAR_WORKSPACE_ID`.

### streamable-http-gateway
Remote cloud bots connect through **`/mcp/v1/stream`** (`POST`, `GET` SSE, and `DELETE` atomic revoke). Control-plane endpoints:
- `POST /tools/swarm.bot-token-issue`: Creates a short-lived `ukar_bot_*` bearer token. Memory stores its SHA-256 hash. It scopes the token to one `workspace_id`, `worker_id`, and `card_task_id`.
- `POST /tools/swarm.bot-token-revoke`: Atomically revokes tokens by `token_id`, `worker_id`, or `run_id`.
- Requests with missing, expired, or revoked tokens return HTTP `401`.
- Cross-workspace, cross-task, or disallowed tool calls return HTTP `403`.

## swarm-multi-runtime-parameters
- `workerId`, `branch`, `runId` (string, required for `swarm.start`).
- `runtime` (`opencode` | `acp` | `cli` | `remote`, optional).
- `pool` (`cloud` | `local`, optional), `sandbox` (string, optional), `maxTurns` (int, optional).

## swarm-multi-runtime-example
```json
{ "workerId": "w1", "branch": "feat/w1", "runId": "run-1", "runtime": "acp", "pool": "local", "prompt": "Implement cardtask" }
```

## swarm-multi-runtime-errors
- `400`: Unsupported runtime or malformed `model`.
- `401` / `403`: Missing, revoked, expired, cross-workspace, or cross-task bot token.
- `429`: `LocalPoolSemaphore` has no free slots.

## swarm-multi-runtime-antipatterns
- Do not start unlimited local Magnitude or Ollama workers in parallel without the shared semaphore.
- Do not write a global `UKAR_WORKSPACE_ID` into harness configuration files.
