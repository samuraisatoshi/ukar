# Agent Swarms Guide — Headless CLIs, Grok Bots, Local & Cloud Models

This playbook shows how to run **parallel AI workers (agent swarms)** under Ukar using different execution techniques — from built-in subagents to headless CLIs (`agy`, `opencode`, `grok`, `claude`), **Grok Bots**, local zero-key **Ollama** / **Magnitude**, and **Ollama Cloud** / API-key providers.

For the full architectural overview of the software factory, see [Software-Factory-Swarm.md](Software-Factory-Swarm.md).

---

## Choose the Right Swarm Technique

| Technique | Runtime / Kind | Auth / Hardware | Best For |
| --- | --- | --- | --- |
| **Native Subagent** | `runtime: "native"` (default) | Built-in, zero extra daemon | Fast, scoped parallel tasks inside one host |
| **Headless Harness CLI** | `runtime: "cli"` / `kind: cli_headless` | Signed-in local CLI (`agy`, `opencode`, `grok`, `claude`) | Reusing subscriptions/CLIs without extra API billing |
| **ACP Local Worker** | `runtime: "acp"` | `grok agent stdio` or `agy acp --stdio` | Deep interactive-grade coding inside an isolated `git worktree` |
| **Remote Cloud / Grok Bot** | `runtime: "remote"` / `kind: xai_responses` | `XAI_API_KEY` + `/mcp/v1/stream` + scoped `ukar_bot_*` token | Scalable remote bots with strict per-task RBAC and atomic revocation |
| **Local Zero-Key** | `pool: "local"` (`ollama` / `magnitude`) | Local GPU / >= 24 GB RAM (macOS Apple Silicon >= 16 GB unified) | High-volume tasks with zero API cost, capped by `LocalPoolSemaphore` |
| **Cloud API (No GPU)** | `ollama_cloud`, `opencode_zen`, `gemini_api`, `openai_compat` | API key in `~/.ukar/env` (`0600`) | Laptops with no GPU or <= 24 GB RAM (no local 12 GB+ model downloads) |

---

## 1. Mix Providers and Models per Role (Heterogeneous Routing)

Ukar does **not** force one provider or one model for every task.
Each of the **9 task roles** (`simple`, `triage`, `file_query`, `grooming`, `reasoning`, `summary`, `guide_factory`, `antagonist`, `embed`) binds independently to any `(provider, model)` pair in `~/.ukar/ai-providers.yaml` (or `config/ai-providers.yaml`).

### Example: No-GPU Laptop (Mix OpenCode API + Grok Bot + Antigravity CLI + Ollama Cloud)

```bash
# 1. Inspect detected CLIs, protocols, and env status
ukar-cli ai providers

# 2. Bind each task role independently in one atomic validated write
ukar-cli ai configure \
  --default-provider opencode-api \
  --role simple=opencode-api:kimi-k2.5 \
  --role triage=opencode-api:kimi-k2.5 \
  --role reasoning=opencode-api:claude-sonnet-4-5,think=false \
  --role grooming=opencode-api:claude-sonnet-4-5,think=false \
  --role summary=opencode-api:claude-sonnet-4-5,think=false \
  --role guide_factory=opencode-api:claude-sonnet-4-5,think=false \
  --role antagonist=grok-bot:grok-4 \
  --role file_query=antigravity:default \
  --role embed=ollama-cloud:embeddinggemma

# 3. Store API keys securely in ~/.ukar/env (mode 0600 — NEVER in YAML)
printf '%s\n' "$OPENCODE_API_KEY" | ukar-cli ai set-key --provider opencode-api --api-key-stdin
printf '%s\n' "$XAI_API_KEY"      | ukar-cli ai set-key --provider grok-bot --api-key-stdin
printf '%s\n' "$OLLAMA_API_KEY"   | ukar-cli ai set-key --provider ollama-cloud --api-key-stdin

# 4. Validate all 9 roles and provider readiness (exit 0 = ready)
ukar-cli ai validate
```

You can also do this live with zero restart by asking:
> *"mcp ukar configure opencode-api for simple and reasoning, grok-bot as cross-vendor antagonist, antigravity for file queries, and ollama-cloud for embeddings"*

### Supported Native Protocols (Never Forced Through OpenAI Compat)

| Provider Name | Protocol (`kind`) | Auth Env Var | Supports `roles.embed`? |
| --- | --- | --- | --- |
| `ollama` | `ollama` (local `/api/generate`, `/api/embed`) | None | Yes |
| `ollama-cloud` | `ollama_cloud` (`https://ollama.com`) | `OLLAMA_API_KEY` | Yes |
| `gemini-api` | `gemini_api` (`generativelanguage.googleapis.com`) | `GEMINI_API_KEY` | Yes |
| `magnitude` / `openrouter` | `openai_compat` | None / `OPENROUTER_API_KEY` | Yes (model-dependent) |
| `grok-bot` | `xai_responses` (`POST /v1/responses`) | `XAI_API_KEY` | No |
| `opencode-api` | `opencode_zen` (`https://opencode.ai/zen/v1`) | `OPENCODE_API_KEY` | No |
| `antigravity` / `agy-cli` | `cli_headless` (`agy -p`) | Local CLI session | No |
| `grok-build` | `cli_headless` (`grok -p`) | Local CLI session | No |
| `opencode-cli` | `cli_headless` (`opencode run`) | Local CLI session | No |
| `claude-cli` | `cli_headless` (`claude -p`) | Local CLI session | No |

---

## 2. Running Swarms with Each Technique

### Technique A — Native Subagents (Fastest Start)
Best for decomposing a card into 2–4 small independent tasks without extra daemons.
- **Prompt:** *"mcp ukar break card CD-101 into independent tasks, check for file conflicts, and run native swarm workers in isolated worktrees"*
- **API payload:**
  ```json
  { "workerId": "w1", "branch": "feat/CT-1", "runId": "run-1", "runtime": "native" }
  ```

### Technique B — Headless Harness CLIs (`agy`, `opencode`, `grok`, `claude`)
Runs each worker as a headless CLI process against an isolated `git worktree`, reusing your signed-in CLI sessions:
- **Antigravity CLI:** `agy -p --output-format text --disable-slash-commands` (prompt via `stdin`)
- **OpenCode CLI:** `opencode run --format default` (prompt via `arg`)
- **Grok Build CLI:** `grok -p --output-format plain --no-subagents --max-turns 1` (supports `--system-prompt`)
- **Claude Code CLI:** `claude -p --output-format text` (prompt via `stdin`)
- **API payload:**
  ```json
  { "workerId": "w-cli", "branch": "feat/CT-2", "runId": "run-1", "runtime": "cli", "maxTurns": 12 }
  ```

### Technique C — ACP Local Workers (`grok agent stdio` / `agy acp --stdio`)
Gives workers interactive-grade tool use over ACP `stdio` inside their own worktree:
```json
{ "workerId": "w-acp", "branch": "feat/CT-3", "runId": "run-1", "runtime": "acp", "pool": "local" }
```

### Technique D — Remote Cloud Workers & Grok Bots (`/mcp/v1/stream`)
Connect remote bots over HTTPS (optionally via [Tailscale](Remote-Tailscale-MCP.md)) using short-lived tokens scoped to **one `(workspace, worker, cardtask)`**:

```bash
# 1. Issue an ephemeral scoped bot token (stored as SHA-256 hash)
curl -X POST http://127.0.0.1:6583/tools/swarm.bot-token-issue \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"workspace_id":"my-app","worker_id":"bot-1","card_task_id":"CT-4"}'

# 2. Launch the remote worker
#    POST /tools/swarm.start -> { "workerId": "bot-1", "branch": "feat/CT-4", "runId": "run-1", "runtime": "remote", "pool": "cloud" }

# 3. Revoke atomically when done (or on error)
curl -X POST http://127.0.0.1:6583/tools/swarm.bot-token-revoke \
  -H "Authorization: Bearer $UKAR_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"worker_id":"bot-1"}'
```

Unauthorized cross-workspace or cross-task tool calls return HTTP `403`. Expired or revoked tokens return HTTP `401`.

### Technique E — Zero-Key Local Routing (Ollama & Magnitude)
On machines with enough GPU/RAM, route Claude Code or OpenCode to local models with zero paid API keys:

```bash
# Register harnesses with local zero-key routing (no global UKAR_WORKSPACE_ID)
node ~/.ukar/install/scripts/register-all.js --harness all --profile split --local-provider ollama
# Or use Magnitude:
node ~/.ukar/install/scripts/register-all.js --harness all --profile split --local-provider magnitude
```

Local swarm workers share `LocalPoolSemaphore` (`UKAR_SWARM_MAX_LOCAL`, default `2`). Starting more local workers than free slots returns HTTP `429` instead of freezing your machine.

---

## Operational Checklist & Guardrails

1. **Check conflicts before launching:** *"mcp ukar check which tasks in sprint SP-12 can run in parallel without touching the same files"* (`kanban_sprint-conflict-detect`).
2. **One `git worktree` per worker:** Never let two parallel workers edit the same checkout.
3. **Cross-vendor review (`Author != Judge`):** Bind `roles.antagonist` to a different provider or model than `roles.reasoning` so reviews catch blind spots.
4. **Monitor & tear down:** Track runs via *"mcp ukar show swarm run status"* or open [Mission Control](Mission-Control.md) at `http://127.0.0.1:6583/web/providers`. Always validate (`cardtask_validate`) and tear down completed runs.
5. **Respect hardware limits:** On no-GPU / <= 24 GB RAM hosts, skip local Ollama/Magnitude and mix `cli_headless` + API-key providers (`ollama-cloud`, `opencode-api`, `grok-bot`, `gemini-api`).

### Common Pitfalls

| Mistake | Fix |
| --- | --- |
| Binding `roles.embed` to `cli_headless`, `grok-bot`, or `opencode-api` | Bind `roles.embed` to `ollama`, `ollama-cloud`, `gemini-api`, or `openai_compat` |
| Writing literal API keys in `ai-providers.yaml` | Use `api_key_env` + `ukar-cli ai set-key --api-key-stdin` (writes `~/.ukar/env` mode `0600`) |
| Setting global `UKAR_AI_PROVIDER` in `~/.ukar/env` | Remove it so per-role routing in `ai-providers.yaml` takes effect |
| Launching unlimited local Ollama workers | Keep `UKAR_SWARM_MAX_LOCAL` low (default `2`) |
| Setting `UKAR_WORKSPACE_ID` globally | Never pin it globally; let worktree/directory resolution bind each worker |

---

## Related Guides

- [Software-Factory-Swarm.md](Software-Factory-Swarm.md) — End-to-end 6-stage factory and org-chart topology
- [oracle-guides/ai-provider-configuration.md](oracle-guides/ai-provider-configuration.md) — Full CLI & MCP reference for `ai-config.*`
- [oracle-guides/swarm-multi-runtime.md](oracle-guides/swarm-multi-runtime.md) — Exact API contract for `swarm.start` and gateway endpoints
- [Remote-Tailscale-MCP.md](Remote-Tailscale-MCP.md) — Exposing `/mcp/v1/stream` to remote bots safely
- [Context-Memory-Economy.md](Context-Memory-Economy.md) — Keeping worker briefs and session contexts small
