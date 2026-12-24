title: "icg.entity-list — List entities filtered by env, type, or compliance status."
namespace: oracle
domain: tools
tags: [icg, entity, list, filter, env, type, compliance]
related_tools: []
search_phrases:
  - "How can I retrieve a list of ICG entities filtered by environment?"
  - "Show me entities of a specific type using icg.entity-list"
  - "List entities with a given compliance status via the ICG API"
  - "icg.entity-list request format"

## icg-entity-list
The **icg.entity-list** tool returns a collection of entities stored in the ICG graph.  
Callers may optionally supply filtering criteria – an environment identifier (`env`), a type identifier (`type_id`), and/or a compliance status (`compliance_status`). When a filter is omitted, the endpoint returns entities unfiltered for that dimension. The underlying handler (`handleEntityList`) processes the request and queries the service layer (`ICGSvc`) to assemble the result set.

## icg-entity-list-parameters
| Parameter           | Type   | Required? | Description                                                                 |
|---------------------|--------|----------|-----------------------------------------------------------------------------|
| `env`               | string | optional | Identifier of the environment to restrict the entity list (e.g., “prod”). |
| `type_id`           | string | optional | Identifier of the entity type to filter on (e.g., “server”, “db”).          |
| `compliance_status`| string | optional | Desired compliance state (e.g., “compliant”, “non‑compliant”).               |

All parameters are optional; providing none yields the complete set of entities.

## icg-entity-list-example
**Request (POST /tools/icg.entity-list)**  
```json
{
  "env": "production",
  "type_id": "aws_instance",
  "compliance_status": "compliant"
}
```

**Successful response (HTTP 200)**  
```json
{
  "entities": [
    {
      "id": "entity-123",
      "type_id": "aws_instance",
      "env": "production",
      "compliance_status": "compliant",
      // additional metadata fields …
    }
    // …more entities
  ]
}
```
*If no filters are supplied, the request body may be `{}` or omitted, and the response will contain all entities.*

## icg-entity-list-errors
No explicit error responses are defined in the provided source. The generic HTTP handler will surface standard errors (e.g., malformed JSON → 400 Bad Request, internal service failure → 500 Internal Server Error).

## icg-entity-list-antipatterns
- **Supplying unknown fields** – The handler expects only `env`, `type_id`, and `compliance_status`. Extra keys are ignored or may trigger a validation error depending on upstream middleware.
- **Treating optional filters as required** – Assuming a non‑empty result set without providing any filter can lead to unexpected large payloads.
- **Sending empty strings instead of omitting parameters** – An empty string is interpreted literally and may filter out all entities rather than acting as “no filter”. Use omission or `null` (if supported) for “no filter”.