title: "icg.gate-list - List all ICG gate definitions"
namespace: oracle
domain: tools
tags: [icg, gate, list, policy, compliance]
related_tools: []
search_phrases:
  - "How can I list all ICG gate definitions?"
  - "Show the ICG gates available in the system"
  - "Get a catalog of ICG gates via the API"
  - "Which endpoint returns ICG gate definitions?"

## icg-gate-list
The `icg.gate-list` tool returns all gate definitions that the ICG service manages.
Call this tool with `POST /tools/icg.gate-list`.
The `ICGHandlers` router sends requests to `handleGateList`.
The source code does not document a request payload or response schema.

## icg-gate-list-parameters
The provided code defines no request parameters.
Send a `POST` request with no JSON body, query parameters, or extra headers.

## icg-gate-list-example
```bash
curl -X POST http://<host>/tools/icg.gate-list
```
Replace `<host>` with the address of your running service.

The available code does not define the response format.
Inspect the actual payload from your deployment.

## icg-gate-list-errors
The source code does not specify error conditions, HTTP status codes, or messages for `handleGateList`.
Error behavior depends on the handler implementation.

## icg-gate-list-antipatterns
- **Do not send a request body.** No payload schema exists. Future versions can ignore or reject unexpected JSON.
- **Do not assume a fixed response shape.** Tight coupling to a guessed schema can break when the service changes.
