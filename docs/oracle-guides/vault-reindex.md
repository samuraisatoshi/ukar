title: "vault-reindex — automatic post-commit delta vs manual full reindex, observability, and content verification"
namespace: oracle
domain: patterns
tags: [vault, reindex, rag, chunker, doc-class, false-fail, delta, embedding, oracle, kb, observability, job-status]
related_tools: [rag_vault-reindex, rag_vault-reindex-status, rag_vault-search, rag_search, rag_metadata-search]
search_phrases:
  - how to confirm vault reindex completed
  - how to verify vault reindex actually indexed documents
  - rag vault reindex status job_id track progress
  - why vault reindex job reported failed while documents appear in search
  - difference between automatic post-commit delta reindex and manual full reindex
  - how to check if a new vault document is indexed in rag
  - doc_class filter in vault semantic search scope-doc kb architecture deploy
  - why vault_search does not prove rag reindex succeeded

## vault-reindex

The `vault` namespace supports two indexing paths:

1. Automatic post-commit delta (CD-842): `.git/hooks/post-commit` detects added or edited `.md` files under the vault root. It runs `go run ./scripts/vault-index/ --files <list>` in the background so commits never block. Internally, that script calls `POST /tools/rag.vault-index` synchronously and creates no `job_id`.
2. Manual full reindex: call `rag_vault-reindex` without `files`. It walks `**/*.md` asynchronously and returns HTTP 202 with `job_id`. Upserts use deterministic IDs (`vault/<relative-path>`), so repeated runs do not duplicate chunks.

`rag.vault-reindex` resolves `<workspace.Directory>/<workspace.VaultRel>` from `X-Ukar-Workspace` (CD-WORKSPACE-VAULTREL-FIELD). `VaultRel` defaults to `"obsidian-vault"`. Override it with `workspace_update id="..." vaultRel="..."` for non-default paths (for example, UKAR-CLI-V3 uses `obsidian_vault`). Otherwise, the walker scans the wrong directory and indexes zero documents silently.

Run full reindex on a first workspace run, after untracked bulk edits, or when suspecting broad index corruption. For normal commits, the automatic delta handles updates.

## vault-reindex-parameters

- `rag_vault-reindex {files?: string[]}`: omit `files` for an async full walk returning 202 `{job_id, status:"running", workspace_id}`. Pass vault-relative `files` for a sync delta returning 200 `{indexed, workspace_id, output}` without `job_id`.
- `rag_vault-reindex-status {job_id}`: poll full walk jobs only. Returns `{job_id, status: running|done|failed, indexed, error?}`.
- `rag_vault-search {query, top_k?, doc_class?}`: runs semantic embedding search inside the `vault` namespace. Only this tool proves a chunk exists in the index. Optional `doc_class` filters by taxonomy (CD-VAULT-CHUNKER-DOCCLASS: `scope-doc`, `kb`, `architecture`, `deploy`, `formal-spec`, `reference`, `note`). Unmapped folders fall back to `note`.
- `rag_search` and `rag_metadata-search`: query the `code` namespace by default with empty `workspace_id`. They cannot verify vault indexing.

## vault-reindex-example

```
# Full flow: start full reindex -> poll -> verify by content
rag_vault-reindex
# Omit files -> async full walk
# -> {"job_id": "reindex-4821...", "status": "running", "workspace_id": "UKAR"}

rag_vault-reindex-status job_id="reindex-4821..."
# -> {"job_id": "reindex-4821...", "status": "running", "indexed": 0}
# ... wait, then poll again ...
# -> {"job_id": "reindex-4821...", "status": "done", "indexed": 812}

# Reliable check: verify indexed content, not only job status
rag_vault-search query="unique phrase from the newly created document" doc_class="kb"
# -> expected chunk appears = reindex confirmed regardless of job status
```

## vault-reindex-errors

- Unknown `job_id` on `rag_vault-reindex-status` returns 404 (`"job not found"`).
- Empty `folder` or `query` returns 400.

Known false negative (CD-VAULT-REINDEX-JOB-FALSE-FAIL): `internal/infra/httpapi/rag/vault.go` sets `status:"failed"` whenever the `go run ./scripts/vault-index/` subprocess exits non-zero. That early return skips checking whether `/tools/rag.vault-index` already committed chunks. A late unrelated error (cleanup, log flush, or one document timeout) marks the job `failed` with `indexed: 0`. Always confirm with `rag_vault-search` before treating `failed` as empty.

Fixed root cause (CD-VAULT-REINDEX-EOF-DIAGNOSE, 2026-09-04): previously, the full walk embedded one chunk per call (~100-115ms each). Large vaults exceeded the 10-minute `exec.CommandContext` timeout, so the parent killed the process with `SIGKILL`. Now `EmbedBatch` (`embedChunksBatched`) batches 128 chunks per call, `classifyReindexOutput` trusts the completion marker even when `runErr != nil`, and the parent timeout is 20 minutes. End-to-end validation indexed 5,367 docs and confirmed them via `rag_vault-search`. Content verification still matters because rare document errors can trigger the same early return.

## vault-reindex-antipatterns

- Do not rerun full reindex only to be sure after an ambiguous status. It wastes Ollama embedding capacity across concurrent sessions. Verify with `rag_vault-search` instead.
- Do not trust job `status` alone before reporting failure. Cross-check with `rag_vault-search`.
- Do not use `vault_search` to confirm RAG indexing. It reads files on disk directly and creates false positives.
- Do not use `rag_search` or `rag_metadata-search` to check vault indexing. They query the `code` namespace.
- Do not poll `rag_vault-reindex-status` after a delta call (`files=...`). Sync deltas create no `job_id` and always return 404.
