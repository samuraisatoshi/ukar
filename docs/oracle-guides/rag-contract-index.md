title: "rag.contract-index — Index or reindex canonical contract documents into the contracts namespace of a workspace"
namespace: oracle
domain: tools
tags: [rag, contract, index, workspace, search]
related_tools: [rag.contract-index, rag.contract-search]
search_phrases:
  - "How do I add contract documents to a workspace via the API?"
  - "Index contracts for a specific workspace using rag.contract-index"
  - "What payload is required for rag.contract-index?"
  - "How many contracts were indexed after calling rag.contract-index?"

## rag-contract-index
The `rag.contract-index` endpoint ingests one or more contract documents into the *contracts* namespace of a given workspace.  
It validates that the request includes a non‑empty `owner_workspace_id` and that the `documents` array is not empty.  
After validation it forwards the documents to the underlying `RAGService.IndexContract` implementation.  
On success it returns a JSON object reporting the number of documents indexed.

## rag-contract-index-parameters
- **owner_workspace_id** – Type: string, Required: yes (must be non‑empty). Effect of omission: HTTP 400 Bad Request with message `owner_workspace_id is required`.
- **documents** – Type: array of objects (minimum length 1), Required: yes. Effect of omission or empty array: HTTP 400 Bad Request with message `documents must not be empty`.

  Each document object contains:
  - **id** – Type: string, Required: yes (contract identifier, same as vault path)  
  - **source** – Type: string (optional), source locator, e.g., vault path.  
  - **text** – Type: string, Required: yes, full contract text (sectioned with H2).  
  - **metadata** – Type: object mapping string → string (optional), arbitrary key/value pairs such as `contract_id`, `contract_type`, `owner_workspace_id`, `status`, `current_version`, `vault_path`.

## rag-contract-index-example
```bash
curl -X POST http://localhost:8080/tools/rag.contract-index \
  -H "Content-Type: application/json" \
  -d '{
        "owner_workspace_id": "workspace-123",
        "documents": [
          {
            "id": "contracts/nda",
            "source": "vault/contracts/nda.md",
            "text": "# NDA\n\nConfidentiality terms ...",
            "metadata": {
              "contract_type": "nda",
              "status": "active"
            }
          },
          {
            "id": "contracts/saas-agreement",
            "text": "# SaaS Agreement\n\nTerms of service ..."
          }
        ]
      }'
```

**Expected response (HTTP 200):**
```json
{
  "indexed": 2
}
```

## rag-contract-index-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `owner_workspace_id` missing or empty | 400 Bad Request | `owner_workspace_id is required` |
| `documents` array missing or empty | 400 Bad Request | `documents must not be empty` |
| `RAGService.IndexContract` returns an error | varies (as produced by `ragErr(err)`) | The error's own message string |

## rag-contract-index-antipatterns
- **Omitting `owner_workspace_id`** – request is rejected with 400; the endpoint cannot infer workspace context.  
- **Sending an empty `documents` array** – also results in 400; the service expects at least one document to process.  
- **Assuming the response contains the indexed documents** – the endpoint only returns the count (`indexed`), not the document payload.  
- **Providing duplicate `id` values without de‑duplication logic** – the underlying service may error or silently overwrite; the API does not enforce uniqueness.  

<!-- Provenance: Go internal/infra/httpapi/rag/contract.go; TypeScript ukar-mcp/src/tools/rag_contract.ts -->
