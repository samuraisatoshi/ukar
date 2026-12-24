title: review gate guide
namespace: oracle
tags: [review, gate, domainmap, rag-index, freshness, ReviewFreshnessPort, ErrReviewGateStale, review-gate]
domain: governance
search_phrases:
  - review gate domainmap rag-index freshness ErrReviewGateStale 422
  - doing to review gate stale artifacts bypass force reason kanban
  - ReviewFreshnessAdapter in-memory job manager gate non-blocking restart

## review-gate
The review gate blocks the `doing` to `review` transition when `domainmap-analyze` or `rag-index` is older than `card.StartedAt`. `ReviewFreshnessPort` in `review_gate_freshness.go` enforces this gate. If the port is nil or the card has no `started_at`, the gate skips the check. When blocked, the gate returns `ErrReviewGateStale` with HTTP 422.

## doing-to-review
Follow this required order:
1. Commit your code.
2. Run `domainmap_analyze workspace_id="WORKSPACE_ID"` to refresh domainmap after the commit.
3. Run `rag_vault-index` to refresh the RAG index after the commit.
4. Run `kanban.card-criteria-meet id="CD-100" index=0` to mark at least one acceptance criterion as met.
5. Run `kanban.card-move id="CD-100" to="review"`.
The gate returns HTTP 422 `ErrReviewGateStale` if `domainmap` or `rag-index` has `FinishedAt` earlier than `card.StartedAt`.

## bypass-review-gate
Run `kanban.card-move id="CD-100" to="review" force=true reason="<required reason>"`. Use this only for infra or config cards with no Go or TypeScript changes. The bypass writes an audited gate record to the board. View it with `kanban.gate-list`.

## review-freshness-adapter
`ReviewFreshnessAdapter` lives in `infra/kanban/review_freshness_adapter.go`. It queries the in-memory `AnalyzeJobManager` and `RAGIndexJobManager`. After a server restart, a missing job counts as fresh (non-blocking by design). If `FinishedAt` is earlier than `card.StartedAt`, the artifact is stale and the gate blocks the move.

## diagnose-review-gate
Run `kanban.next-step card_id="CD-100"` to list stale artifacts explicitly. Run `kanban.gate-list card_id="CD-100"` to inspect gates saved on the board.

## errors-review-gate
- `doing` to `review` without a fresh domainmap: HTTP 422 `ErrReviewGateStale`.
- `doing` to `review` without a fresh `rag-index`: HTTP 422 `ErrReviewGateStale`.
- Server restart clears in-memory jobs: the gate becomes non-blocking by design.
- Nil port: the gate stays inactive and allows the transition without checks.
