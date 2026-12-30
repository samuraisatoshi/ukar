---
title: Optional MANS Episodic Memory Sidecar
domain: workflows
keywords:
  - mans
  - episodic memory
  - sidecar
  - context pack
  - antigen
  - lymphatic
  - episode recall
  - episode consolidate
search_phrases:
  - how to enable mans episodic memory sidecar in ukar
  - automatic context pack episodic recall and anti patterns
  - configure UKAR_EPISODIC_MEMORY_PLUGIN mans environment variables
  - como ativar memoria episodica mans no ukar automaticamente
  - como o ukar grava tentativas falhas e consolida episodios no mans
---

# Optional MANS Episodic Memory Sidecar

Ukar can connect to an optional out-of-process **MANS** sidecar via the `mans.ukar.memory v1.0` contract (`actor: "ukar"`, `epistemic_grade: "OBSERVED_FACT"`). When disabled (default), Ukar runs standalone with zero overhead.

## activation

Set the environment variables in `~/.ukar/env` (mode `0600`) before starting `ukar-core`:

```bash
UKAR_EPISODIC_MEMORY_PLUGIN=mans
# Transport precedence: UKAR_MANS_MCP_CMD > UKAR_MANS_UNIX_SOCK > UKAR_MANS_HTTP_URL
UKAR_MANS_HTTP_URL=http://127.0.0.1:8788
# Optional bearer auth when MANS requires Plane 2 auth:
# MANS_MCP_AUTH_TOKEN_FILE=/path/to/mans-token
# Optional recall timeout ceiling (default 150 ms):
# UKAR_MANS_RECALL_TIMEOUT_MS=150
```

## automatic-workspace-lifecycle

When enabled, `ukar-core` runs MANS automatically without extra agent tool calls:

1. **Read (`context_pack`)**: queries `episode_recall` with a strict fail-open `150 ms` ceiling (`include_antigens: true`, `include_resident: true`) and injects active anti-patterns, resident memory, and prior solutions into the budgeted pack.
2. **Write — Failed attempts (`context_failed-attempt-record`)**: enqueues async `segment_record` with a deterministic `antigen_id` so future sessions warn against the dead end.
3. **Write — Solutions (`kanban_card-move -> done`, `workspace_kb-add`)**: enqueues async `segment_record` (`working_solution` / `kb_lesson`) and automatically invokes `antigen_resolve` for any failed-attempt antigen tracked on that card.
4. **Consolidation (`context_session-finish`, `kanban_sprint-close` / auto-close)**: enqueues async `episode_consolidate` (`run_sleep: true`, `max_resident_bytes: 2048`) to compact episodes and refresh the resident block.

All write hooks execute off the request critical path in a bounded FIFO worker and fail open if MANS is offline.
