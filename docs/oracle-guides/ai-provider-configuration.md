---
title: "ai-provider-configuration: heterogeneous multi-protocol AI provider and per-role model routing"
domain: workflows
tags: [ai, providers, models, routing, roles, ollama-cloud, opencode, grok-bot, grok-build, antigravity, gemini-api, installer, low-resource, setup]
related_tools: [ai-config.get, ai-config.set-role, ai-config.set-provider, ai-config.validate, config.get, healthcheck]
search_phrases:
  - how to configure different AI providers and models per task role in ukar
  - setup ukar without local ollama or magnitude on a low-resource or no-gpu machine
  - configure antigravity grok build grok bot opencode api key and ollama cloud
  - use provider A model A for one task and provider A model B or provider B model C for another task
  - autonomous llm agent setup for ai-providers.yaml and api keys
  - ai-config.get ai-config.set-role ai-config.set-provider ai-config.validate parameters
  - como configurar diferentes provedores e modelos de IA por tipo de tarefa no ukar
  - configurar ukar sem ollama local em computador sem gpu com 17gb ram
---

## ai-provider-configuration
Ukar does not require a single AI provider or a single model for all tasks. It also does not require local Ollama or Magnitude.
Each of the 9 canonical task roles binds independently to any `(provider, model)` pair in `~/.ukar/ai-providers.yaml` (or `config/ai-providers.yaml`, override via `UKAR_AI_PROVIDERS_PATH`).

- **No-GPU / low-resource hosts (<= 24 GB RAM on Linux/Windows/macOS Intel, <= 16 GB unified RAM on Apple Silicon):** Skip local Ollama completely and mix Harness CLIs and native API-key providers.
- **Native non-OpenAI protocols (never forced through OpenAI compatibility):**
  - `ollama` — local Ollama (`/api/generate`, `/api/embed`).
  - `ollama_cloud` — native Ollama Cloud (`/api/chat`, `/api/embed`) with `Authorization: Bearer $OLLAMA_API_KEY` at `https://ollama.com`.
  - `xai_responses` — native xAI Responses API (`POST /v1/responses`) with `XAI_API_KEY` for **Grok Bot**.
  - `opencode_zen` — native **OpenCode API** router (`https://opencode.ai/zen/v1`, `OPENCODE_API_KEY`) switching between Anthropic `/messages`, OpenAI `/responses`, Gemini `:generateContent`, and `/chat/completions` per model family.
  - `gemini_api` — native Gemini `generateContent` and `embedContent` with `x-goog-api-key: $GEMINI_API_KEY` for **Antigravity / Gemini API**.
  - `cli_headless` — local Harness CLI (**Antigravity** `agy`, **Grok Build** `grok`, **OpenCode** `opencode`, **Claude Code** `claude`) supporting `prompt_mode: stdin|arg` and `system_flag`.
  - `openai_compat` — generic OpenAI-compatible servers (Magnitude, OpenRouter, vLLM, LiteLLM).

### Canonical Task Roles (9)
`simple`, `triage`, `file_query`, `grooming`, `reasoning`, `summary`, `guide_factory`, `antagonist`, `embed`.

- Note: `cli_headless`, `xai_responses`, and `opencode_zen` do not serve embeddings directly. Bind `roles.embed` to `ollama`, `ollama_cloud`, `gemini_api`, or `openai_compat`.

## ai-provider-configuration-cli
Use `ukar-cli ai` BEFORE or AFTER `ukar-core` starts. All commands print machine-readable JSON and work offline.

```bash
# 1. Inspect available providers, wire protocols, CLI detection, and env status
./bin/ukar-cli ai providers

# 2. Configure heterogeneous per-role routing in ONE atomic validated write
#    - simple & triage -> Provider A (opencode-api), Model A
#    - reasoning, grooming, summary, guide_factory -> Provider A (opencode-api), Model B
#    - antagonist -> Provider B (grok-bot), Model C (cross-vendor!)
#    - file_query -> Harness CLI (antigravity)
#    - embed -> Provider C (ollama-cloud), Model D
./bin/ukar-cli ai configure \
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

# 3. Store API keys safely in ~/.ukar/env (mode 0600, NEVER in YAML)
printf '%s\n' "$OPENCODE_API_KEY" | ./bin/ukar-cli ai set-key --provider opencode-api --api-key-stdin
printf '%s\n' "$XAI_API_KEY"      | ./bin/ukar-cli ai set-key --provider grok-bot --api-key-stdin
printf '%s\n' "$OLLAMA_API_KEY"   | ./bin/ukar-cli ai set-key --provider ollama-cloud --api-key-stdin

# 4. Validate schema, all 9 roles, and provider readiness (exit 0 = healthy)
./bin/ukar-cli ai validate
```

You can also pass a full JSON payload with `--json '<json>'` or `--json -` (stdin), or configure a single role with `ukar-cli ai set-role`, or register a custom endpoint with `ukar-cli ai set-provider`.

At install time, `ukar-install` accepts repeatable `--role` flags:
```bash
./bin/ukar-install --yes --ukar-dir "$PWD" --cli opencode \
  --role simple=opencode-api:kimi-k2.5 \
  --role reasoning=opencode-api:claude-sonnet-4-5,think=false \
  --role antagonist=grok-bot:grok-4 \
  --role embed=ollama-cloud:embeddinggemma
```

## ai-provider-configuration-mcp
When `ukar-core` is already running, all 4 live tools are workspace-free under profile `ukar-code` (HTTP `POST /tools/ai-config.*`):

- `ai-config.get` (`{ config_path? }`): returns providers, protocols, all 9 resolved roles, and live readiness (never exposes secrets).
- `ai-config.set-role` (`{ default_provider?, role?, provider?, model?, think?, num_ctx?, roles?: { <role>: { provider, model, think?, num_ctx? } } }`): updates one role or a heterogeneous batch map atomically. Takes effect immediately without restarting `ukar-core`.
- `ai-config.set-provider` (`{ name, kind, base_url?, api_key_env?, protocol?, command?, args?, model_flag?, system_flag?, prompt_mode?, default_model?, keep_alive?, timeout_sec? }`): adds or updates a provider backend. Inline `api_key` is rejected with HTTP `400`.
- `ai-config.validate` (`{ config_path? }`): validates YAML, resolves all 9 roles, and probes every referenced provider.

## ai-provider-configuration-antipatterns
- Do not write literal API keys into `ai-providers.yaml` or pass `api_key` in JSON/MCP payloads. Validation rejects inline secrets with `ErrInlineSecret` (HTTP `400`). Always use `api_key_env` plus `ukar-cli ai set-key --api-key-stdin` (writes `~/.ukar/env` mode `0600`).
- Do not set a global `UKAR_AI_PROVIDER` in `~/.ukar/env` when using heterogeneous per-role routing. A global `UKAR_AI_PROVIDER` overrides `roles.<role>.provider` in YAML; `ukar-cli ai configure` automatically strips stale `UKAR_AI_PROVIDER=` lines from `~/.ukar/env`.
- Do not use `ollama_url` or pull local 12 GB+ Ollama models on no-GPU / <= 24 GB RAM hosts.
- Do not assign `roles.embed` to a `cli_headless` or chat-only API provider (`grok-bot`, `opencode-api`); assign `roles.embed` to `ollama`, `ollama_cloud`, `gemini_api`, or `openai_compat`.
