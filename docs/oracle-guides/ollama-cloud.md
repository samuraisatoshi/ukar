title: "ollama-cloud - optional Ollama Cloud gateway with -cloud suffix and local fallback"
namespace: oracle
domain: patterns
tags: [ollama, cloud, gateway, api-key, fallback, cooldown, inference, free-tier, quota, ukar-core]
related_tools: [kanban_fast-track, vault_compress-folder]
search_phrases:
  - how to use ollama cloud models in ukar without downloading weights
  - ollama.cloud file API_KEY -cloud suffix routing
  - local fallback when ollama cloud hits 429 usage limit cooldown
  - which ollama cloud models are on the free tier
  - ollama signin local daemon proxy -cloud model localhost
  - error model requires ollama cloud but no credential file

## ollama-cloud

This optional gateway routes `ukar-core` inference to Ollama Cloud (`CD-OLLAMA-CLOUD-GATEWAY` + `CD-OLLAMA-CLOUD-FALLBACK`, 2026-08-15).
Local Ollama stays the default. Without the credential file, behavior matches classic local mode.
To enable it, create `<ukar-root>/ollama.cloud` (dotenv format, gitignored, never commit).
Add `API_KEY=<key from ollama.com/settings/keys>` and optional `FALLBACK_MODEL=<local model>`.
Routing depends on the model name.
A model ending in `-cloud` (for example, `gpt-oss:120b-cloud`) goes to `https://ollama.com` with Bearer auth after stripping the suffix.
Any model without `-cloud` always goes to local Ollama.
Inference runs on Ollama servers with zero weight downloads and zero local GPU or RAM load.
The free tier allows one model per process. The gateway serializes cloud calls with a mutex.
Usage limits apply per session (~3h) and per week. Embeddings always stay local (`embeddinggemma`).
Logs and errors mask the API key as `[MASKED]`.

## ollama-cloud-parameters

In `ollama.cloud`, `API_KEY=` is mandatory. Paste the full key with no spaces or newlines, or auth returns 401.
Use `printf 'API_KEY=%s\n' "$(pbpaste)" > ollama.cloud`.
`FALLBACK_MODEL=` is optional. The default tries the suffix-free model name locally.
Env overrides are `UKAR_OLLAMA_CLOUD_FILE` (credential file path) and `UKAR_OLLAMA_CLOUD_URL` (endpoint for tests).
Error behavior:
- `-cloud` with no credential file -> error `"requires Ollama Cloud but no ollama.cloud credential file is configured"` (no silent fallback).
- Limit error (429 or 4xx mentioning usage, rate limit, or quota) -> one loud fallback (`slog.Warn`) to local `FALLBACK_MODEL` plus in-memory cooldown. Cooldown uses server `Retry-After` or retries in 1h. During cooldown, `-cloud` routes straight to local without spending a request.
- Non-limit error (401 auth, 404 model, network) -> propagates with context and does not fall back.

## ollama-cloud-example

```
# Enable once: copy the API key from the Ollama key settings page
printf 'API_KEY=%s\n' "$(pbpaste)" > ollama.cloud
echo 'FALLBACK_MODEL=granite4.1:3b' >> ollama.cloud

# Any tool with ollama_model accepts the -cloud suffix
kanban_fast-track title="..." ollama_model="gpt-oss:120b-cloud"

# Alternative free-tier path without an API key: local daemon proxy
ollama signin                       # once, interactive
ollama pull gpt-oss:120b-cloud      # downloads only a manifest (KBs), not weights
curl -s localhost:11434/api/chat -d '{"model":"gpt-oss:120b-cloud", ...}'
```

Free catalog measured on 2026-08-15 (real probe; 403 means paid):
- Free: `gpt-oss:120b`, `gpt-oss:20b`, `nemotron-3-ultra/super/nano:30b`, `gemma4:31b`, `minimax-m3`.
- Paid: `qwen3.5:397b`, `kimi-k3/k2.6/k2.7-code`, `deepseek-v4-*`, `glm-5.x`, `minimax-m2.7`, `mistral-large-3:675b`.

Quota usage measured: 64 requests to `gpt-oss` use about 4% of a free session.
`minimax-m3` uses about 10x more quota per request because of verbose reasoning. Do not use `minimax-m3` as default for frequent tasks.

## ollama-cloud-errors

- `401 Unauthorized` with a key that looks right on the portal: copying often adds spaces, line breaks, or drops characters. Copy again with `pbpaste`.
- `/api/tags` is public (returns 200 without auth). Do not use it to test credentials. Test with a 1-token chat request instead.
- `403 "this model requires a subscription"`: the model is not in the free tier, even though the catalog lists it.
- `429` or limit error: triggers automatic local fallback and cooldown (see parameters).
- The free tier rejects two concurrent cloud calls. The gateway serializes calls; external harnesses must run one model at a time.

## ollama-cloud-antipatterns

- Do not commit `ollama.cloud`. Keep it gitignored because it contains a credential.
- Do not validate the API key with `/api/tags`. That endpoint is public.
- Do not run a cloud model for frequent tasks without checking quota cost per request (`minimax-m3` costs ~10x `gpt-oss`).
- Do not expect fallback on auth or model errors. Fallback covers usage limits only, so real errors stay visible.
- Do not run parallel cloud bake-offs or batches on the free tier.
- Do not send embeddings to the cloud. Embeddings stay local by design.

## ollama-cloud-installer-advisory

`ukar-install` detects low-resource hosts (`CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY`).
Criteria: Windows, total RAM <= 16GB, and no dedicated GPU.
It uses the `Win32_VideoController` heuristic and fails safe so detection errors never trigger false warnings.
Before installing Ollama on these hosts, the wizard offers two options:
1. Configure Ollama Cloud: prompt for the API key and write `<UKARDir>/ollama.cloud`. It pins `OLLAMA_REASONING_MODEL=gpt-oss:20b-cloud` in `~/.ukar/env`. It skips the local `gpt-oss:20b` download; `embeddinggemma` and `llama3.2` stay local.
2. Skip local Ollama: write no `OLLAMA_URL` and download no models.

In non-interactive `--yes` mode, the installer cannot prompt for an API key.
If a valid `ollama.cloud` exists in `UKARDir`, it keeps that file.
Otherwise, it skips local Ollama and prints a warning. It never assumes local Ollama is safe on a low-resource host.
