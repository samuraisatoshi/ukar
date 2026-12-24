title: "deploy.manifest-remove-subscription - delete a Pub/Sub subscription by name"
namespace: oracle
domain: tools
tags: [deploy, manifest, subscription, delete]
related_tools: [deploy.manifest-add-subscription, deploy.manifest-add-flag, deploy.manifest-remove-flag, deploy.manifest-add-service]
search_phrases:
  - "How do I delete a Pub/Sub subscription from a deploy manifest?"
  - "Delete a subscription by name with the deploy tool"
  - "What is the API call to delete a subscription in the manifest?"
  - "deploy.manifest-remove-subscription usage example"

## deploy-manifest-remove-subscription

`deploy.manifest-remove-subscription` accepts a `POST` request. It deletes a Pub/Sub subscription by name from the deploy manifest. The HTTP API registers the route at `/tools/deploy.manifest-remove-subscription`. A Zod schema checks the payload for a non-empty `subscription` string and all shared `svcEnv` fields.

## deploy-manifest-remove-subscription-parameters

| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| *(fields from `svcEnv`)* | - | Yes* | Service-environment fields from `...svcEnv`. Check the codebase for concrete field names. |
| `subscription` | string | Yes | Non-empty name of the Pub/Sub subscription to delete from the manifest. |

*Missing any required `svcEnv` field fails request validation.

## deploy-manifest-remove-subscription-example

**Request**

```json
POST /tools/deploy.manifest-remove-subscription HTTP/1.1
Content-Type: application/json

{
  "projectId": "my-gcp-project",
  "environment": "prod",
  "subscription": "orders-processor-sub"
}
```

**Typical Successful Response**

```json
{
  "status": "ok",
  "message": "Subscription 'orders-processor-sub' removed from manifest."
}
```

*(Exact response fields depend on the handler. This example shows expected success semantics.)*

## deploy-manifest-remove-subscription-errors

| Condition | HTTP Status | Message (typical) |
| --- | --- | --- |
| Missing or empty `subscription` field | 400 Bad Request | `"Invalid request: `subscription` is required."` |
| Missing required `svcEnv` fields | 400 Bad Request | `"Invalid request: service environment fields are required."` |
| Internal processing failure | 500 Internal Server Error | `"Failed to remove subscription."` |

## deploy-manifest-remove-subscription-antipatterns

- **Omitting `subscription`:** the Zod schema rejects the request. Always pass a non-empty string.
- **Using the wrong HTTP method (for example, `GET`):** the endpoint accepts only `POST`. Other methods return 404 or 405.
- **Misspelling the field name (for example, `subcription`):** validation fails because the schema expects `subscription`.
- **Sending unrelated extra fields:** the handler ignores extra fields, or validation fails if they conflict with `svcEnv`.

*Provenance: Go file `internal/infra/httpapi/deploy/manifest.go`; TypeScript file `ukar-mcp/src/tools/deploy.ts`*
