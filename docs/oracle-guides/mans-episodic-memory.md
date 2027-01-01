---
title: Optional MANS Episodic Memory Sidecar
domain: workflows
keywords:
  - mans
  - episodic memory
  - sidecar
  - multi-workspace
  - context pack
  - antigen
  - lymphatic
  - episode recall
  - episode consolidate
  - precheck
  - quarantine
  - swarm memory
search_phrases:
  - is mans available for any workspace in ukar
  - enable mans for any workspace workspace.json ukar_memory_enabled
  - how agents discover if mans is available in a workspace
  - how to enable mans episodic memory sidecar in ukar
  - automatic context pack episodic recall and anti patterns
  - configure UKAR_EPISODIC_MEMORY_PLUGIN mans environment variables
  - how swarm workers use collective episodic memory precheck and quarantine
  - mans disponivel para qualquer workspace no ukar
  - como habilitar um novo workspace no mans para usar com o ukar
  - como ativar memoria episodica mans no ukar automaticamente
  - como o ukar grava tentativas falhas e consolida episodios no mans
---

# Optional MANS Episodic Memory Sidecar

Ukar connects to an optional out-of-process **MANS** sidecar (`>= 0.15.0` Agent VM or Plane 2) via `mans.ukar.memory v1.0` (`actor: "ukar"`, epistemic ceiling `OBSERVED_FACT`). When disabled (default), Ukar runs standalone with zero overhead.

## Multi-Workspace Availability and Opt-In

MANS is available to **any** Ukar workspace. Each workspace stays strictly sovereign and isolated by its `workspace_id` slug, with no shared mutable state and no implicit cross-workspace reads.

To enable a specific workspace on the MANS host:

1. Create `<MANS_WORKSPACES_ROOT>/<slug>/workspace.json` (mode `0600`, no symlinks):
   `{"id":"<slug>","ukar_memory_enabled":true}`
2. Add `"consult_policy":"explicit_ro"` only if you want other workspaces to read lessons from this workspace via explicit `consult[]` requests (max 4 peers, `O_RDONLY`).

To discover availability at runtime from any agent or swarm worker:

- Call `episodic_precheck` (or `context_pack` with `include_precheck: true`) and check `"enabled": true`.
- On the host CLI, run `ukar-cli plugin status --plugin mans`.

## Activation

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

## Canonical Topics and Durable State

Ukar never uses raw ephemeral IDs (`CD-*`, `CT-*`, `KB-*`, UUIDs, or timestamps) as MANS `topic` values. Every event maps to a reusable canonical slug (`<= 63` bytes) derived from work type, epic, tags, or subsystem keywords so episodes stay below the MANS 256-node ontology cap and share risk priors across cards.

When migration `0172_mans_sync_state` is applied, `ukar-core` persists `(workspace_id, scope_key, topic, episode_id)` and unresolved antigens in Postgres (falling back seamlessly to in-memory maps if unavailable).

## Automatic Workspace and Swarm Lifecycle

1. **Read (`context_pack`)**: queries `episode_recall` with a strict fail-open `150 ms` ceiling (`include_antigens: true`, `include_resident: true`) and returns separated fields: `episodic_antigens`, `resident_memory`, `episodic_lessons`, `peer_consultations`, and optional `precheck`. Explicit read-only peer reads require `consult: ["peer-ws"]` (max 4, never implicit).
2. **Entry Briefings (KV-cache friendly)**: `context.session-start`, `context.compact-resume`, `cardtask.dispatch`, `swarm.start`, and `kanban.agent-context-resolve` append active antigens, resident lessons, and precheck status in tool responses or initial task messages — never inside static system prompts.
3. **Write — Failed attempts and gates**: `context_failed-attempt-record`, `swarm_fail`, rejected `cardtask_validate`, and non-`PASS` `kanban_patch-verdict-record` record `kind: "failed_attempt"` with a deterministic `antigen_id`.
4. **Write — Solutions and decisions**: `swarm_complete` stages unverified claims as `QUARANTINED`. Approved `cardtask_validate`, `PASS` verdicts, `kanban_card-move -> done`, and `workspace_kb-add` (`kind: "lesson"`) record `OBSERVED_FACT` and resolve tracked antigens. `qa_decide` records `kind: "decision"`.
5. **Consolidation**: `context_session-finish` and `kanban_sprint-close` trigger `episode_consolidate` (`run_sleep: true`, `max_resident_bytes: 2048`) with honest `succeeded`, `failed`, or `revised` outcomes.

## Agent Tools (Workspace Profile)

- `episodic_precheck`: runs MANS `mans_precheck` (or a conservative `episode_recall` fallback on Plane 2) before risky edits and returns `ALLOW`, `CAUTION`, or `BLOCK`.
- `episodic_quarantine-review`: runs `list`, `promote` (to `OBSERVED_FACT` only), or `reject` on quarantined claims during review.

All write hooks execute off the critical path in a bounded FIFO worker and fail open if MANS is offline. For full world-model training (`GBDT` / sparse `MLP` / causal mining), run `mans-node sleep-learn --workspace-dir <ws> --verify-mode auto` on the MANS host between sessions.
