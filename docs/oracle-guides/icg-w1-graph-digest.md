title: "ICG W1 - graph core tools (type, relation, entity, edge, view, diff) (agent digest)"
domain: tools
search_phrases:
  - "icg entity type relation register"
  - "infrastructure control graph node edge"
  - "icg.type-register icg.entity-register icg.graph-view"

## icg.type-register

`icg.type-register` registers a new `EntityType` in the ICG graph. It requires `entityType` (string) to identify the entity category. It accepts optional `description` (string) and `attributes` (`[]string`). It returns the registered `EntityType` with a generated `id`. Duplicate registration returns HTTP 409. First run `icg.type-check` to confirm the type is valid. Then call `icg.type-register` to register it.

## icg.type-register-parameters

- `entityType` (string, required): unique kebab-case category name in the ICG graph. Missing value returns HTTP 400 `"entityType is required"`.
- `description` (string, optional): readable description of the type.
- `attributes` (`[]string`, optional): custom attribute keys allowed on entities of this type.
- All fields are case-sensitive.

## icg.type-register-example

`icg.type-register entityType="cloudrun-service" description="Google Cloud Run service managed by ICG" attributes=["region","project","env"]` registers the type. It returns `{id, entityType, description, attributes, created_at}`. Call `icg.type-list` with no parameters to list all registered types.

## icg.type-register-errors

- Empty `entityType`: returns HTTP 400 because the tool requires `entityType`.
- Duplicate `entityType`: returns HTTP 409 because the type already exists.
- Empty attribute key: returns HTTP 422 because an attribute name cannot be empty.
- Database error: returns HTTP 500 internal error.

## icg.type-register-antipatterns

Do not register generic names like `"resource"` or `"service"` without a provider prefix. Do not reuse types from other domains. Register only your own ICG catalog. Keep the provider prefix on every record. Do not omit `entityType` in batch imports. In batch imports, each entity needs `id` and `entityType`. Validate entities before you call the tool.

## icg.type-list

`icg.type-list` returns all `EntityType` entries registered in the ICG graph. It requires no parameters. Pass optional `domain` (string) to filter by domain prefix. It returns an array of `EntityType` with `id`, `entityType`, `description`, `attributes`, and `created_at`. Example: `icg.type-list(domain: "gcp")`.

## icg.type-list-parameters

- `domain` (string, optional): filters types whose name starts with this case-sensitive value.
- Without `domain`, the tool returns all types.
- The tool sorts results by `created_at` ascending.

## icg.type-list-example

`icg.type-list` returns all types. `icg.type-list domain="gcp"` returns only types with `entityType` starting with `"gcp"`. An empty array means no type exists yet. This is not an error.

## icg.type-list-errors

- Invalid characters in `domain`: returns HTTP 422 indicating a failure without details.
- Database error: returns HTTP 500 internal server error.
- No registered types: returns HTTP 200 with an empty array, not HTTP 404.

## icg.type-list-antipatterns

Do not call `icg.type-list` to check if one type exists before registration. `icg.type-register` already returns HTTP 409 on conflict. Cache types in your session to avoid extra round-trips.

## icg.relation-register

`icg.relation-register` defines an edge type between two `EntityType` values. It requires `relationType`, `fromType`, and `toType` (all strings). Both `fromType` and `toType` must exist via `icg.type-register`. Optional `description` (string) describes the relation meaning. It returns the `RelationType` with `id` and `relationType`.

## icg.relation-register-parameters

- `relationType` (string, required).
- `fromType` (string, required): source `EntityType`.
- `toType` (string, required): target `EntityType`.
- Invalid `fromType` or `toType` returns HTTP 422 `"entity type not found: <type>"`.

## icg.relation-register-example

`icg.relation-register relationType="publishes-to" fromType="cloudrun-service" toType="pubsub-topic" description="service publishes events to topic"` returns `{id, relationType, fromType, toType, created_at}`. Call `icg.relation-list` to list all relations.

## icg.relation-register-errors

- Empty `relationType`: returns HTTP 400.
- Unknown `fromType` or `toType`: returns HTTP 422.
- Duplicate `relationType` for the same pair: returns HTTP 409 `"relation type already exists"`.

## icg.relation-register-antipatterns

Do not define two-way relations by registering the same pair twice. Use the correct semantic direction. Do not use `icg.relation-register` for ad-hoc edges that do not match real infrastructure dependencies. Reuse existing edges instead.

## icg.relation-list

`icg.relation-list` returns all edge types registered in the ICG graph. It requires no parameters. Pass optional `fromType` or `toType` (strings) to filter edges for a specific `EntityType`. It returns an array of `RelationType` with `id`, `relationType`, `fromType`, `toType`, and `description`.

## icg.relation-list-parameters

Filter graph edges where `fromType` matches a string, `toType` matches a string, or both match. The tool returns an empty result if nothing matches.

## icg.relation-list-example

`icg.relation-list fromType="cloudrun-service"` returns all relations where `"cloudrun-service"` is the source. `icg.relation-list` returns the full catalog of relations.

## icg.relation-list-errors

- Unknown `fromType` or `toType` conversion note: the source lists status code 200 for no match (not related to an empty array failure).
- Database error: returns HTTP 500 internal system error.

## icg.relation-list-antipatterns

Do not assume a `relationType` exists without calling `icg.relation-list`. `icg.edge-link` validates against the database and returns HTTP 422 for missing relations. Check `icg.graph-view` for instance edges before calling `icg.relation-list`, because missing relations return HTTP 422.

## icg.entity-register

`icg.entity-register` registers a concrete entity in the ICG graph. It requires `entityId` (string, such as `"acme-api-api-prod"`), `entityType` (existing `EntityType` string), and `workspaceId` (string). It accepts optional `attributes` (`map[string]string`) for metadata. It returns the `Entity` with `id`. It is idempotent by `entityId`: repeated calls update `attributes`.

## icg.entity-register-parameters

- `entityId` (string, required): unique entity identifier in the workspace.
- `entityType` (string, required): must exist in the type catalog.
- `workspaceId` (string, required): source Ukar workspace.
- `attributes` (`map[string]string`, optional): metadata key-value pairs.

## icg.entity-register-example

`icg.entity-register entityId="acme-api-api-prod" entityType="cloudrun-service" workspaceId="acme-api" attributes={region:"us-central1",env:"prod"}` returns `{id, entityId, entityType, workspaceId, attributes, created_at}`. Run `icg.graph-view entityId="acme-api-api-prod"` to view it in the graph.

## icg.entity-register-errors

- HTTP 400: empty `entityId` or `entityType`, or missing `workspaceId`.
- HTTP 400: credential-shaped metadata value (PEM private key, URI with embedded user:password, JWT, Google API key, or AWS access key).
- HTTP 422: unknown `entityType` or unknown `workspaceId`.

## icg.entity-register-antipatterns

Do not put spaces or special characters in `entityId`. Use kebab-case with an environment suffix, such as `"api-prod"` or `"db-dev"`. Do not register the same entity in multiple workspaces. Scope it to its source workspace to avoid conflicts across environments.

## icg.entity-get

`icg.entity-get` takes required `entityId` (string) and `workspaceId` (string). It checks whether the entity exists for those values. It returns HTTP 404 if missing. If found, it returns the full entity with all `attributes`.

## icg.entity-get-parameters

Pass `entityId` and `workspaceId` strings. Both values are case-sensitive and must match the original registration exactly.

## icg.entity-get-example

`icg.entity-get entityId="acme-api-api-prod" workspaceId="acme-api"` returns `{id, entityId, entityType, workspaceId, attributes, created_at, updated_at}`. It returns HTTP 404 if the entity does not exist.

## icg.entity-get-errors

- Empty `entityId`: returns HTTP 400 `"entityId is required"`.
- Entity missing: returns HTTP 404 `"entity not found"`.
- Empty `workspaceId`: returns HTTP 400.

## icg.entity-get-antipatterns

Use `icg.entity-list` with filters instead of looping over `icg.entity-get`. Do not confuse semantic `entityId` with internal database primary key `id`.

## icg.entity-update

`icg.entity-update` updates `attributes` on an existing entity. It requires `entityId` (string), `workspaceId` (string), and `attributes` (`map[string]string` with at least one pair). The merge overwrites existing keys, adds new keys, and keeps unmentioned keys. It returns the updated entity.

## icg.entity-update-parameters

Pass the entity ID, workspace ID, and new attributes to update. Example request from the source digest: `POST https://www.googleapis.com/spaces/v1/spaces/{workspaceId}/entities/{entityId}/attributes { "attributes": { "{attributeName}": "{attributeValue}" } }`.

## icg.entity-update-example

`icg.entity-update entityId="acme-api-api-prod" workspaceId="acme-api" attributes={env:"staging",revision:"v2.3"}` merges the new values into existing `attributes`. It returns the entity with an updated `updated_at`.

## icg.entity-update-errors

- Missing `entityId`: returns HTTP 404.
- Empty `attributes`: returns HTTP 400 `"attributes must not be empty"`.
- Database error: returns HTTP 500 internal server error.

## icg.entity-update-antipatterns

Do not replace all `attributes` without reading first via `icg.entity-get`. Merge preserves old values silently when you omit them. Pass an empty string to delete a key explicitly.

## icg.entity-list

`icg.entity-list` returns entities registered in the graph. It accepts optional `workspaceId` (string), `entityType` (string), `limit` (int, default 100), and `offset` (int, default 0). It returns an array of `Entity`. Use it to inventory the graph or check existing entities before creating edges.

## icg.entity-list-parameters

Filter workspace resources with optional `workspaceId` and `entityType` (default `null`). Combined filters use AND logic. Pagination accepts optional `limit` (default 100) and `offset` (default 0).

## icg.entity-list-example

`icg.entity-list workspaceId="acme-api" entityType="cloudrun-service"` returns all Cloud Run services in workspace `acme-api`. `icg.entity-list limit=50 offset=100` paginates results.

## icg.entity-list-errors

- `limit` above maximum: returns HTTP 422.
- Missing `entityType` records: returns an empty array.
- Database error: returns a server error.

## icg.entity-list-antipatterns

Do not call `icg.entity-list` without filters on large graphs. Use `workspaceId` and `entityType` to limit result size. Do not confuse it with `icg.graph-view`, which returns the subgraph of one entity.

## icg.entity-delete

`icg.entity-delete` deletes an entity and all edges referencing it using Postgres `ON DELETE CASCADE`. It requires `entity_id` (string). Before deletion, it emits `EntityEvent{Op: deleted, Before: snapshot}`. It returns HTTP 204 No Content on success. On failure, it raises `icg.error.entityDeleteFailed`. Use it to clean up decommissioned or orphan entities.

## icg.entity-delete-parameters

- `entity_id` (string, required): ID of the entity to delete. Deletion is immediate and cascades to dependent edges. There is no confirmation step or soft-delete.

## icg.entity-delete-example

`icg.entity-delete entity_id="acme-api-api-prod"` deletes the entity and all edges where it is `from_id` or `to_id`. It returns HTTP 204 with no body. Run `icg.entity-get id="acme-api-api-prod"` next to confirm HTTP 404.

## icg.entity-delete-errors

- Empty `entity_id`: returns HTTP 400 `"entity_id is required"`.
- Entity missing: returns HTTP 404.
- Database error: returns HTTP 500.

## icg.entity-delete-antipatterns

Do not delete entities that still represent live resources. Use `icg.entity-update` or wait for real decommissioning. Do not expect soft-delete or undo. The audit trail (`EntityEvent Op=deleted`) keeps the `"before"` snapshot, but physical deletion happens immediately.

## icg.edge-link

`icg.edge-link` creates a directional edge between two existing entities. It accepts `fromEntityId`, `toEntityId`, `relationType`, `workspaceId`, and optional `attributes`. `relationType` must exist in the relation catalog. The call is idempotent: repeated calls update only `attributes`. It returns the created `Edge`.

## icg.edge-link-parameters

Pass the required source `entityId`, target `entityId`, and existing `relationType`. Pass optional `attributes` as a string-to-string map.

## icg.edge-link-example

`icg.edge-link fromEntityId="acme-api-api-prod" toEntityId="acme-api-db-prod" relationType="depends-on" workspaceId="acme-api"` creates the edge. It returns `{id, fromEntityId, toEntityId, relationType, workspaceId, attributes, created_at}`.

## icg.edge-link-errors

- Missing `fromEntityId` or `toEntityId`: returns HTTP 422 `"entity not found: <id>"`.
- Missing `relationType`: returns HTTP 422 `"relation type not found: <type>"`.
- Invalid `workspaceId`: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.edge-link-antipatterns

Do not create edges before confirming both entities exist via `icg.entity-get`. Register new relation types via `icg.relation-register` first. Otherwise the call returns HTTP 422 immediately.

## icg.graph-view

`icg.graph-view` returns the subgraph centered on one entity. It requires `entityId` (string) and `workspaceId` (string). Optional `depth` (int, default 1) expands neighbors across multiple hops. It returns `{entity, edges: [{from, to, relationType, attributes}], neighbors: [Entity]}`. Adjust `depth` to inspect dependencies before deploy or compliance tasks.

## icg.graph-view-parameters

Returns adjacent edges for an entity as JSON objects. In this digest, each edge lists `"sourceId"`, `"targetId"`, and `"weight"`.

## icg.graph-view-example

`icg.graph-view entityId="acme-api-api-prod" workspaceId="acme-api" depth=2` returns the entity, incoming and outgoing edges within 2 hops, and neighbor entities with `attributes`.

## icg.graph-view-errors

- Missing `entityId`: returns HTTP 404.
- `depth` above 5: returns HTTP 422 `"depth exceeds maximum of 5"`.
- Empty `workspaceId`: returns HTTP 400.

## icg.graph-view-antipatterns

Use `depth=1` for point checks, such as checking direct children. Use `depth=2` for first-degree impact checks. Avoid depths above 5 to prevent high memory and CPU use on large graphs.

## icg.diff

`icg.diff` compares the current ICG graph with a prior snapshot or an inferred IaC plan state. It requires `workspaceId` (string). Pass optional `snapshotId` (string) or `from` (ISO8601 string) for time comparison. It returns `{added, removed, modified}` lists of entities and edges.

## icg.diff-parameters

- `workspaceId` (string, required).
- `snapshotId` (string, optional): ID of a saved snapshot.
- `desde` (string, ISO8601, optional): compares against the graph state at that time.
- If you omit both, the tool compares against the latest workspace snapshot.

## icg.diff-example

`icg.diff workspaceId="acme-api" desde="2026-06-01T00:00:00Z"` returns all entities and edges added, removed, or modified since June 1, 2026 in workspace `acme-api`.

## icg.diff-errors

- Missing `workspaceId`: returns HTTP 404.
- Invalid `snapshotId` format: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.diff-antipatterns

Do not use `icg.diff` for real-time monitoring. Call it only before deployments or scheduled assessments. Do not confuse it with `icg.test-drift`, which compares the ICG graph with real GCP state.
