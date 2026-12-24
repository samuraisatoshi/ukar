title: "icg.diff — Diff the ICG graph between two environments."
namespace: oracle
domain: tools
tags: ["icg","diff","graph","environment"]
related_tools: []
search_phrases:
  - "How can I compare the ICG graphs of two environments?"
  - "Show differences between two ICG environments."
  - "Get diff of ICG graph between env_a and env_b."
  - "What changed in the ICG graph when moving from environment A to B?"

## icg-diff
The `icg.diff` tool uses HTTP `POST /tools/icg.diff`.
It calls `handleGraphDiff` to compute the structural diff between the ICG graphs of two environments.
Send both environment identifiers in the request body.

## icg-diff-parameters
- `env_a` (string, required): baseline environment identifier for the diff. Missing or invalid values trigger validation errors (typically HTTP 400).
- `env_b` (string, required): second environment identifier to compare against `env_a`. Missing or invalid values trigger validation errors (typically HTTP 400).

## icg-diff-example
```bash
curl -X POST http://<host>/tools/icg.diff \
  -H "Content-Type: application/json" \
  -d '{
        "env_a": "staging",
        "env_b": "production"
      }'
```
The service returns a JSON payload describing the graph differences between `staging` and `production`.
The backend implementation defines the exact response structure.

## icg-diff-errors
- **400 Bad Request**: `env_a` or `env_b` is missing, empty, or not a string (Zod schema validation fails).
- **500 Internal Server Error**: `handleGraphDiff` hits an unexpected failure (for example, missing environments or graph read errors). The service defines the exact message.

## icg-diff-antipatterns
- Do not omit `env_a` or `env_b`. Always send both strings, or validation rejects the request.
- Do not send non-string values. Numbers, objects, and arrays trigger HTTP 400.
- Do not compare an environment with itself. Identical IDs return no useful changes and waste compute.
