title: "rag.contract-search — Semantic search over canonical contract documents"
namespace: oracle
domain: tools
tags: [rag, contract, search, semantic]
related_tools: []
search_phrases:
  - "How do I run a semantic search over workspace contracts?"
  - "Find contract sections that match a query in a workspace"
  - "Get top-k contract chunks for a query"

## rag-contract-search
The `rag.contract-search` tool runs a semantic search over canonical contract documents in one workspace. It sends the request to `SearchContract` on `RAGService`. That method returns matching contract chunks with metadata such as `contract_id` and `contract_type`. The endpoint accepts JSON and checks required fields. If `top_k` is absent or 0 or less, the handler sets `top_k` to `5`. The handler returns the matches in JSON under the `results` key.

## rag-contract-search-parameters
| Parameter | Type | Required | Notes |
| --- | --- | --- | --- |
| `owner_workspace_id` | string | **Yes** | Workspace identifier that owns the contracts. |
| `query` | string | **Yes** | Free-form search query text. |
| `top_k` | integer | No | Maximum number of results. Minimum is 1. The TypeScript schema limits this value to 20. Values of 0 or less default to `5`. |
| `contract_id` | string | No | Optional filter that limits results to chunks from one contract. |

## rag-contract-search-example
**Request (cURL)**
```bash
curl -X POST http://localhost:8080/tools/rag.contract-search \
  -H "Content-Type: application/json" \
  -d '{
        "owner_workspace_id": "ws_12345",
        "query": "payment terms renewal",
        "top_k": 3,
        "contract_id": "contract_987"
      }'
```

**Successful response (HTTP 200)**
```json
{
  "results": [
    {
      "chunk_id": "c1",
      "text": "The agreement may be renewed annually...",
      "score": 0.92,
      "metadata": {
        "contract_id": "contract_987",
        "owner_workspace_id": "ws_12345",
        "contract_type": "service",
        "status": "active",
        "current_version": "v3",
        "section_heading": "Renewal",
        "vault_path": "/contracts/contract_987/v3/renewal.md"
      }
    }
  ]
}
```

**Minimal request (default values)**
```bash
curl -X POST http://localhost:8080/tools/rag.contract-search \
  -H "Content-Type: application/json" \
  -d '{
        "owner_workspace_id": "ws_12345",
        "query": "termination clause"
      }'
```
The handler defaults `top_k` to `5` and returns up to five matching chunks.

## rag-contract-search-errors
| Condition | HTTP Status | Message |
| --- | --- | --- |
| Missing `owner_workspace_id` | 400 Bad Request | `owner_workspace_id is required` |
| Missing `query` | 400 Bad Request | `query is required` |
| Service failure (for example, RAG backend error) | From `ragErr(err)` (often 500) | Returns the error message from `svc.SearchContract`. |
| Invalid JSON body | 400 Bad Request | `httputil.DecodeJSON` returns a decode error. |

## rag-contract-search-antipatterns
- Do not omit required fields. The handler returns HTTP 400. Always send `owner_workspace_id` and `query`.
- Do not send `top_k` as 0 or negative. The handler replaces it with `5`. Send a positive integer from 1 to 20.
- Do not send an empty string for `contract_id` when you want a filter. An empty string disables the filter. Send a valid non-empty contract identifier.
- Do not send `top_k` above 20. The TypeScript schema caps `top_k` at 20 and rejects larger values on the client side.

<!-- Provenance: Go internal/infra/httpapi/rag/contract.go; TypeScript ukar-mcp/src/tools/rag_contract.ts -->
