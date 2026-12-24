title: "antagonist-gate — Cross-vendor post-production antagonist review gate"
namespace: oracle
domain: governance
tags: [antagonist, gate, cardtask-move, review, cross-vendor, magnitude, ollama, artifact-hash]
related_tools: [cardtask.move, workspace.kb-add]
search_phrases:
  - "antagonist gate cardtask move to review blocked refuted indeterminate"
  - "cross-vendor antagonist author_vendor magnitude ollama artifact_hash"
  - "antagonist escalation qa_ask sessionqa trace"

## antagonist-gate
The antagonist gate blocks `cardtask_move(to="review")` when the antagonist refutes task `postconditions` against the artifact. The post-production antagonist lives at `internal/app/kanban/antagonist_service.go`. The hook calls `POST /tools/kanban.antagonist-challenge`. It sends the blind three-field contract (`problem_context`, `resolution_premise`, `produced_resolution`) and routing-only `author_vendor`.

## cross-vendor-selection
In v2.0.0, `SelectCrossVendorBackend` removes the single-vendor lock:
- The server configures backends from `MAGNITUDE_URL`, `OLLAMA_URL` (`NewLocalInferenceForModelNoThink`, variable `UKAR_ANTAGONIST_OLLAMA_MODEL`), and optional `claude-cli`.
- If `author_vendor` matches a backend (for example `"magnitude"`), the selector skips that backend. An author never judges its own output.
- Every verdict contains `judge_vendor`, `judge_model`, and a SHA-256 `artifact_hash`. `ClearedForArtifact` uses this hash for TOCTOU verification.
- `handleChallenge` limits inference to **50s**. This stays below the server `60s` `WriteTimeout`.
- Slow models return structured fail-closed `indeterminate` JSON and do not drop the TCP socket.

## outcomes
- `not_refuted`: The antagonist finds no concrete contradiction. This clears the gate.
- `refuted`: The antagonist finds a real contradiction with plausible damage. It blocks the gate with `findings` and `confidence`.
- `indeterminate`: Backend failure, timeout, incomplete contract, or off-schema output occurred. It fails closed and blocks the transition.

## escalation-and-trace
For `refuted` or `indeterminate` outcomes, the gate escalates with `qa_ask` (`channel="antagonist-gate"`). It also saves a trace entry with `workspace.kb-add` and tag `antagonist-trace`. Both side effects use best-effort delivery.
