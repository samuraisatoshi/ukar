title: "icg.entity-update - Update the name, parent, or metadata of an entity"
namespace: oracle
domain: tools
tags: [icg, entity, update, metadata, graph]
related_tools: [icg.entity-get, icg.entity-register, icg.entity-delete, icg.entity-list]
search_phrases:
  - "How do I update the name of an entity in ICG?"
  - "Change the parent of an entity with icg.entity-update"
  - "Which payload updates metadata on an ICG entity?"
  - "Error when calling icg.entity-update without id"

## icg-entity-update
The `icg.entity-update` tool updates attributes on an existing entity in the ICG graph.
Use it to change `name`, change `parent_id`, or add and overwrite keys in `metadata`.
Call this tool with `POST /tools/icg.entity-update` and a JSON payload.

## icg-entity-update-parameters
- **id**
  - Type: `string`
  - Required: Yes
  - Description: Unique identifier of the entity to update.

- **name**
  - Type: `string`
  - Required: No
  - Description: New entity name. If you omit this field, the current name stays unchanged.

- **parent_id**
  - Type: `string`
  - Required: No
  - Description: Identifier of the new parent entity. If you omit this field, the parent link stays unchanged.

- **metadata**
  - Type: `record<string, unknown>`
  - Required: No
  - Description: Key-value metadata map to apply. Missing keys stay unchanged. New keys add or overwrite existing values.

## icg-entity-update-example
```bash
curl -X POST http://localhost:8080/tools/icg.entity-update \
  -H "Content-Type: application/json" \
  -d '{
        "id": "entity-123",
        "name": "New Entity Name",
        "parent_id": "parent-456",
        "metadata": {
          "owner": "team-alpha",
          "environment": "production"
        }
      }'
```
Expected response: JSON object with the updated entity.
The ICG service defines the exact response format.

## icg-entity-update-errors
- **400 Bad Request**: `id` is missing, or the payload does not match the expected schema.
- **500 Internal Server Error**: An unexpected service failure happens during the update.

## icg-entity-update-antipatterns
- **Do not omit `id`.** Without it, the service cannot identify the target entity and returns `400`.
- **Do not send explicit `null` for optional fields.** Omit fields you do not want to change. Explicit `null` can trigger unintended clearing or rejection.
- **Do not send reserved keys or invalid types in `metadata`.** The field accepts `unknown` values. Keys that conflict with internal ICG attributes can cause errors or inconsistent state.
