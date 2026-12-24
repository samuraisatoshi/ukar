title: "icg.relation-list - List all registered relation types"
namespace: oracle
domain: tools
tags: [icg, relation, list, discovery]
related_tools: []
search_phrases:
  - "How do I retrieve all relation types from ICG?"
  - "List registered relations with icg.relation-list"
  - "What API call returns ICG relation types?"
  - "Show the icg.relation-list request format"

## icg-relation-list
The `icg.relation-list` tool exposes an HTTP `POST` endpoint at `/tools/icg.relation-list`.
It lists all registered relation types in the Infrastructure Configuration Graph (ICG) system.
The source defines no request payload fields.
Callers invoke the handler without required parameters.

## icg-relation-list-parameters
- None. The source defines no request body fields or query parameters. Send an empty JSON object `{}`.

## icg-relation-list-example
```bash
curl -X POST http://<host>/tools/icg.relation-list \
  -H "Content-Type: application/json" \
  -d '{}'
```

The response contains the list of relation types from `handleRelationList`.
The supplied code does not define the exact JSON structure.

## icg-relation-list-errors
The repository does not define explicit error handling for this endpoint.
The source lists no specific HTTP status codes or error messages.

## icg-relation-list-antipatterns
- Do not send unexpected fields. The handler expects no parameters, and extra fields have undocumented behavior.
- Do not omit the JSON body. Send at least `{}` because missing bodies can cause a malformed request error.
