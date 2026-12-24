title: "icg.entity-register — Register a new entity instance in the ICG."
namespace: oracle
domain: tools
tags: [icg, entity, register, metadata, env]
related_tools: []
search_phrases:
  - "How do I create a new entity in the ICG?"
  - "Register an entity instance via the icg toolset"
  - "Add a new ICG entity with id, type, and metadata"

## icg-entity-register
The **icg.entity-register** tool creates a new entity instance inside the ICG (Infrastructure Configuration Graph).  
It expects a JSON payload describing the entity’s identifier, type, environment, name, optional parent relationship, and optional free‑form metadata.  
When invoked, the handler `handleEntityRegister` receives the payload, validates it against the schema defined in TypeScript, and registers the entity in the underlying graph store.

## icg-entity-register-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `id` | string | **Yes** | Unique identifier for the entity being created. |
| `type_id` | string | **Yes** | Identifier of the entity type (must correspond to a type previously registered via `icg.type-register`). |
| `env` | string | **Yes** | The environment (e.g., “dev”, “prod”) to which the entity belongs. |
| `name` | string | **Yes** | Human‑readable name of the entity. |
| `parent_id` | string | No | Identifier of a parent entity, establishing a hierarchical relationship. |
| `metadata` | record<string, unknown> | No | Arbitrary key/value pairs for additional information (e.g., tags, configuration data). |

## icg-entity-register-example
**Request**

```http
POST /tools/icg.entity-register HTTP/1.1
Content-Type: application/json

{
  "id": "srv-12345",
  "type_id": "server",
  "env": "prod",
  "name": "payments-api",
  "parent_id": "cluster-01",
  "metadata": {
    "region": "us-east-1",
    "instance_type": "m5.large"
  }
}
```

**Typical successful response** (exact payload depends on the server implementation; at minimum a 200 OK status is returned).

## icg-entity-register-errors
| Condition | HTTP Status | Message (typical) |
|-----------|-------------|-------------------|
| Missing any required field (`id`, `type_id`, `env`, `name`) | 400 Bad Request | “validation error: field X is required” |
| `type_id` does not refer to a registered type | 400 Bad Request | “invalid type_id: unknown entity type” |
| Duplicate `id` already exists in the graph | 409 Conflict | “entity with id X already exists” |
| Invalid JSON payload (malformed) | 400 Bad Request | “invalid JSON payload” |

## icg-entity-register-antipatterns
- **Omitting required fields** – leads to a 400 validation error; always provide `id`, `type_id`, `env`, and `name`.  
- **Using an undefined `type_id`** – the tool does not auto‑create types; register the type first via `icg.type-register`.  
- **Supplying non‑string values for required fields** – schema expects strings; other types trigger validation errors.  
- **Overloading `metadata` with large binary blobs** – while allowed, it can degrade performance and storage; keep metadata lightweight and textual where possible.

<!-- Sources: /Users/alice/Documents/DevLabs/typescript/ukar/internal/infra/httpapi/icg/handler.go, /Users/alice/Documents/DevLabs/typescript/ukar/ukar-mcp/src/tools/icg.ts -->