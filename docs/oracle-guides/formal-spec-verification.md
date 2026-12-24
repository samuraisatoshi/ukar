title: "formal-spec.verify-scaffold and formal-spec.verify-drift — Spock verification specs and drift gate"
namespace: oracle
domain: tools
tags: [formal-spec, spock, verification, mutation, drift-gate, review, tested]
related_tools: [formal-spec.verify-scaffold, formal-spec.verify-drift, ontology.drift-list]
search_phrases:
  - "How do I scaffold a Spock verification spec with negative mutations"
  - "formal-spec.verify-scaffold covered_files sync_commit"
  - "formal-spec.verify-drift check stale hashes before moving review to tested"

## formal-spec-verification
### formal-spec-verify-scaffold
**formal-spec.verify-scaffold** (`POST /tools/formal-spec.verify-scaffold`) creates a `VerificationSpec` for the current git `HEAD` (`sync_commit`). It records SHA-256 hashes for every file in `covered_files`. It also renders a Spock skeleton with `safe_model` and one negative mutation model (`bug_<invariant>`) for each invariant.

Parameters:
- `id` (string, required): Unique spec identifier.
- `card_id` (string, optional): Parent Kanban card ID for drift gating.
- `title` (string, required): Short title.
- `engine` (`"spock"` | `"real-surface"`, optional): Defaults to `"spock"`.
- `covered_files` (string[], required): Relative repository file paths.
- `invariants` (string[], required): Invariant names that require caught negative mutations.
- `persist` (boolean, optional): Save the spec JSON to `spec/verification/<id>.json`.

### formal-spec-verify-drift
**formal-spec.verify-drift** (`POST /tools/formal-spec.verify-drift`) compares live SHA-256 hashes against stored specs. It checks that every declared invariant has at least one caught negative mutation (`caught: true`).

When the tool finds drift:
1. The drift recorder adds a drifted `verified_by` edge to `ontology.drift-list`.
2. The Kanban `review -> tested` formal drift gate blocks the transition with HTTP `422`.
3. Fix the drift or add `formal_drift_waived` card metadata to clear the block.

Parameters:
- `workspace_id` (string, optional): Target workspace.
- `spec_id` (string, optional): Check a single spec.
- `card_id` (string, optional): Check all specs for a card.

## formal-spec-verification-parameters
- `id`, `title`, `covered_files`, `invariants`: Required for `verify-scaffold`.
- `spec_id` or `card_id`: Required for `verify-drift`.

## formal-spec-verification-example
```json
{ "id": "vs-drift", "card_id": "CD-SWARM-14", "title": "Drift Gate", "covered_files": ["internal/domain/formalspec/verification.go"], "invariants": ["NoStaleSpec"] }
```

## formal-spec-verification-errors
- `400`: Missing `id`, `title`, or target identifier.
- `422`: Stale file hashes or uncaught mutations block the Kanban `review -> tested` transition.

## formal-spec-verification-antipatterns
- Do not set `caught: true` on a mutation until it fails on a broken model variant.
