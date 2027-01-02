---
title: "Org-Chart Swarm Roles, Claim-First Gate, and Single-Writer Lander"
domain: workflows
tags: [swarm, org-chart, lander, claim-first, perf-demon, concurrency, main-branch]
related_tools: [swarm.claim, swarm.release, swarm.land-submit, swarm.land-claim, swarm.land-finish, swarm.land-status, swarm.start]
search_phrases:
  - "How do I claim a card before editing in a multi-agent swarm"
  - "How does the single-writer Lander serialize merges to main"
  - "org-chart roles backlog research formalizer executor perf_demon lander"
  - "perf_demon measured_benchmark requirement before landing"
  - "swarm.claim swarm.land-submit swarm.land-claim swarm.land-finish"
---

## org-chart-lander-overview
**EP-ORG-CHART-LANDER-01 (`v1.25.0`)** formalizes two tracks and a single-writer landing lock for `main`:

- **Strategy track:** `backlog` (triage & claim gate), `research` (Parabok evals & Pareto), `formalizer` (Domain Ontology & Spock/TLA+ specs).
- **Delivery track:** `executor` (general implementation in isolated worktrees), `perf_demon` (performance specialist requiring `measured_benchmark=true`), `lander` (**only writer allowed to land onto `main`**).

**Formal spec:** `spec/org_chart_lander.spock` (verified by `tlc-rs` — no double claim, single verifying writer, only `lander` lands, all 4 gates mandatory, `perf_demon` benchmark mandatory).

## org-chart-lander-tools
All 6 tools live under profile **`ukar-kanban`** (`POST /tools/swarm.*`):

1. **`swarm.claim`** `{ workspace_id?, card_id, actor?, org_role?, ttl_minutes? }`
   - Atomically reserves exclusive ownership of `card_id` (default TTL 30m, max 1440m).
   - Same actor renews; expired claim may be taken over; active claim held by another actor returns **HTTP `409`**.
2. **`swarm.release`** `{ workspace_id?, card_id, actor? }`
   - Releases a claim. Non-admin actors releasing another actor's claim receive **HTTP `403`**.
3. **`swarm.land-submit`** `{ workspace_id?, card_id, source_branch, target_branch?, requested_by?, claimed_role? }`
   - Enqueues a branch for serialized landing (default `target_branch: "main"`). Auto-resolves `claimed_role` from active claim when omitted.
4. **`swarm.land-claim`** `{ workspace_id?, target_branch?, lander_id?, actor_role }`
   - Requires `actor_role: "lander"` (**HTTP `403`** otherwise).
   - Atomically promotes the oldest queued request to `verifying` under PostgreSQL partial unique index `uq_swarm_landing_verifying` (**HTTP `409`** when another card is already verifying).
5. **`swarm.land-finish`** `{ workspace_id?, landing_id, lander_id?, actor_role, action, gates?, reason? }`
   - Requires `actor_role: "lander"` (**HTTP `403`** otherwise).
   - `action: "land"` fails closed (**HTTP `422`**) unless `integrated`, `review_pass`, `edges_clean`, and `formal_clean` are all `true` (plus `measured_benchmark: true` for `perf_demon`). Auto-releases the card claim on success.
   - `action: "reject"` requires a non-empty `reason` and frees the single-writer slot immediately.
6. **`swarm.land-status`** `{ workspace_id?, target_branch?, status? }`
   - Lists landing queue entries in chronological order.
7. **`swarm.claims-list`** `{ workspace_id? }`
   - Lists active unexpired card claims for a workspace.

Mission Control displays both active claims and the serialized Lander queue under **`/web/governance`**.

Set `require_lander: true` in `.ukar/release-policy.yaml` to require a `verifying` or `landed` Lander entry on the target branch during `release.preflight` / `release.push`.

Pass optional `orgRole` to **`swarm.start`** (`backlog`, `research`, `formalizer`, `executor`, `perf_demon`, `lander`) to stamp `orgRole`, `orgTrack`, and role contract guidance into the worker brief.

## org-chart-lander-errors
- `400`: Invalid `org_role` or missing `workspace_id`.
- `403`: Non-owner releasing a claim, cross-workspace mismatch, or non-`lander` calling `land-claim` / `land-finish`.
- `404`: Landing request not found (or queue empty).
- `409`: Card already claimed or another landing is already `verifying` on the target branch.
- `422`: Missing landing gates or `perf_demon` missing `measured_benchmark: true`.
