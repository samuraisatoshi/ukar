title: "icg.type-list - List all registered entity types."
namespace: oracle
domain: tools
tags: ["icg", "type", "list", "entity", "registry"]
related_tools: ["icg.type-register","icg.relation-register","icg.relation-list","icg.entity-register","icg.entity-get","icg.entity-update","icg.entity-list","icg.entity-delete","icg.entity-refresh-status","icg.edge-link","icg.graph-view","icg.derive-consumers","icg.gate-check","icg.policy-add","icg.policy-list","icg.policy-deactivate","icg.compliance-eval","icg.compliance-report","icg.diff","icg.assess-schedule","icg.assess-status","icg.gate-list","icg.import-from-state","icg.discover","icg.entity-history","icg.edge-history","icg.lifecycle-next","icg.resolve-config","icg.env-workspace-link","icg.snapshot-export","icg.snapshot-restore"]
search_phrases:
  - "How do I list all entity types in ICG?"
  - "Show the registered types with icg.type-list"
  - "What tool returns the list of types from ICG?"
  - "Get all entity type definitions from the ICG API"

## icg-type-list
`icg.type-list` is a POST endpoint at `"/tools/icg.type-list"`. `handleTypeList` handles this route. It returns all entity types registered in the ICG system. Send no request payload. The handler calls the service layer to read the type data and returns a JSON array.

## icg-type-list-parameters
- **None** - Send no query parameters, URL segments, or request body fields. A plain POST request works.

## icg-type-list-example
```bash
curl -X POST http://localhost:8080/tools/icg.type-list
```
**Expected response (simplified):**
- HTTP 200 OK.
- `Content-Type: application/json`.
- Body: a JSON array of registered entity types. The handler code sets the exact structure.

## icg-type-list-errors
- The handler defines no explicit error responses. Any status other than HTTP 200 comes from generic server errors, such as HTTP 500 Internal Server Error.

## icg-type-list-antipatterns
- **Use GET or another HTTP verb.** The router registers this endpoint only for POST. Other verbs return "method not allowed" (HTTP 502 or 404, based on mux config). They do not run the handler.
- **Send a request body.** The handler reads no payload. Extra JSON or form data does nothing and causes confusion.
- **Assume a fixed response schema.** The source does not document the exact JSON shape. Treat the payload as opaque. Do not hard-code field names.
