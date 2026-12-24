title: "ICG W1 - graph core tools (type, relation, entity, edge, view, diff)"
domain: tools
search_phrases:
  - "icg entity type relation register"
  - "infrastructure control graph node edge"
  - "icg.type-register icg.entity-register icg.graph-view"

## icg.type-register

`icg.type-register` registers a new `EntityType` in the ICG graph. It requires `entityType` (string, such as `"cloudrun-service"` or `"pubsub-topic"`). It accepts optional `description` (string) and `attributes` (`[]string`). It returns the registered `EntityType` with a generated `id`. Each type name is unique. Duplicate registration returns HTTP 409. Call this tool before `icg.entity-register`.

## icg.type-register-parameters

- `entityType` (string, required): unique kebab-case entity category name in the ICG graph.
- `description` (string, optional): readable description of the type.
- `attributes` (`[]string`, optional): custom attribute keys allowed on entities of this type.
- All fields are case-sensitive. Empty `entityType` returns HTTP 400 `"entityType is required"`.

## icg.type-register-example

`icg.type-register entityType="cloudrun-service" description="Google Cloud Run service managed by ICG" attributes=["region","project","env"]` registers the type. It returns `{id, entityType, description, attributes, created_at}`. Call `icg.type-list` with no parameters to list all types.

## icg.type-register-errors

- Empty `entityType`: returns HTTP 400 `"entityType is required"`.
- Duplicate `EntityType`: returns HTTP 409 `"entity type already exists"`.
- Empty key in `attributes`: returns HTTP 422 `"attribute name must not be empty"`.
- Database error: returns HTTP 500 `"internal error"`.

## icg.type-register-antipatterns

Do not register generic names like `"resource"` or `"service"` without a provider prefix. Do not reuse types from other domains such as `domainmap`. ICG keeps its own catalog. Do not omit `entityType` in batch imports. Validate inputs before you call the tool.

## icg.type-list

`icg.type-list` returns all `EntityType` entries registered in the ICG graph. It requires no parameters. Optional `domain` (string) filters by prefix such as `"gcp"` or `"aws"`. It returns an array of `EntityType` with `id`, `entityType`, `description`, `attributes`, and `created_at`. Use it to discover types before `icg.entity-register`.

## icg.type-list-parameters

- `domain` (string, optional): filters types whose `entityType` starts with this case-sensitive value.
- Without parameters, the tool returns all types.
- The tool sorts results by `created_at` ascending.

## icg.type-list-example

`icg.type-list` returns all types. `icg.type-list domain="gcp"` returns only types whose `entityType` starts with `"gcp"`. An empty array means no type exists yet. This is not an error.

## icg.type-list-errors

- Invalid characters in `domain`: returns HTTP 422.
- Database error: returns HTTP 500 `"internal error"`.
- No registered types: returns HTTP 200 with an empty array, not HTTP 404.

## icg.type-list-antipatterns

Do not call `icg.type-list` to check one type before registration. `icg.type-register` returns HTTP 409 on conflict. Do not filter by `domain` on every runtime call. Cache types per session to avoid extra round-trips.

## icg.relation-register

`icg.relation-register` defines an edge type between two `EntityType` values. It requires `relationType`, `fromType`, and `toType` (all strings). `fromType` and `toType` must exist via `icg.type-register`. Optional `description` (string) explains the relation meaning. It returns the `RelationType` with `id`. Use it to model category dependencies such as `"cloudrun-service"` -> `deploys-on` -> `"cloudrun-revision"`.

## icg.relation-register-parameters

- `relationType` (string, required): kebab-case edge name such as `"deploys-on"` or `"subscribes-to"`.
- `fromType` (string, required): source `EntityType`.
- `toType` (string, required): target `EntityType`.
- `description` (string, optional).
- Missing `fromType` or `toType` returns HTTP 422 `"entity type not found: <type>"`.

## icg.relation-register-example

`icg.relation-register relationType="publishes-to" fromType="cloudrun-service" toType="pubsub-topic" description="service publishes events to topic"` returns `{id, relationType, fromType, toType, created_at}`. Call `icg.relation-list` to list all relations.

## icg.relation-register-errors

- Empty `relationType`: returns HTTP 400.
- Missing `fromType` or `toType`: returns HTTP 422.
- Duplicate `relationType` for the same pair: returns HTTP 409 `"relation type already exists"`.
- Database error: returns HTTP 500.

## icg.relation-register-antipatterns

Do not define two-way relations by registering the same pair twice. Use the correct semantic direction. Do not use `icg.relation-register` for ad-hoc edges that do not reflect real infrastructure dependencies.

## icg.relation-list

`icg.relation-list` returns all edge types registered in the ICG graph. It requires no parameters. Optional `fromType` and `toType` (strings) filter edges for a specific `EntityType`. It returns an array of `RelationType` with `id`, `relationType`, `fromType`, `toType`, and `description`. Use it to read the graph schema before `icg.edge-link`.

## icg.relation-list-parameters

- `fromType` (string, optional): filters edges matching `fromType`.
- `toType` (string, optional): filters edges matching `toType`.
- You can combine both filters. An empty result is not an error.

## icg.relation-list-example

`icg.relation-list fromType="cloudrun-service"` returns all relations where `"cloudrun-service"` is the source. `icg.relation-list` returns the full relation catalog.

## icg.relation-list-errors

- Unknown `fromType` or `toType`: returns HTTP 200 with an empty array, not HTTP 422.
- Database error: returns HTTP 500.

## icg.relation-list-antipatterns

Do not assume a `relationType` exists without calling `icg.relation-list`. `icg.edge-link` checks the database and returns HTTP 422 for missing relations. Do not call `icg.relation-list` per entity. Use `icg.graph-view` to see edges on one instance.

## icg.entity-register

`icg.entity-register` registers a concrete entity in the ICG graph. It requires `entityId` (string, such as `"acme-api-api-prod"`), `entityType` (existing `EntityType`), and `workspaceId` (Ukar workspace string). Optional `attributes` (`map[string]string`) stores metadata. It returns the `Entity` with `id`. Re-registering the same `entityId` updates `attributes`.

## icg.entity-register-parameters

- `entityId` (string, required): unique entity identifier in the workspace (such as `"acme-api-api-prod"` or `"payments-db-dev"`).
- `entityType` (string, required): must exist in the type catalog.
- `workspaceId` (string, required): source Ukar workspace.
- `attributes` (`map[string]string`, optional): metadata key-value pairs (such as `{region: "us-central1", env: "prod"}`).

## icg.entity-register-example

`icg.entity-register entityId="acme-api-api-prod" entityType="cloudrun-service" workspaceId="acme-api" attributes={region:"us-central1",env:"prod"}` returns `{id, entityId, entityType, workspaceId, attributes, created_at}`. Call `icg.graph-view entityId="acme-api-api-prod"` to view it in the graph.

## icg.entity-register-errors

- Empty `entityId` or `entityType`: returns HTTP 400.
- Missing `entityType`: returns HTTP 422 `"entity type not found"`.
- Missing `workspaceId`: returns HTTP 422.
- Credential-shaped metadata value (PEM private key, URI with embedded user:password, JWT, Google API key, AWS access key): returns HTTP 400 `"metadata contains a credential-shaped value"`.
- ICG stores config references, not secrets. Secret Manager names (such as `secret_env_vars`) and connection strings without embedded credentials remain allowed. The check inspects the value format, not the key name. `icg.entity-update` runs the same check on `attributes`/metadata.
- Database error: returns HTTP 500.

## icg.entity-register-antipatterns

Do not use spaces or special characters in `entityId`. Use kebab-case with an environment suffix (such as `"api-prod"` or `"db-dev"`). Do not register the same entity in multiple workspaces. Scope it to its source workspace.

## icg.entity-get

`icg.entity-get` returns one concrete entity by `entityId` and `workspaceId`. It returns HTTP 404 if missing. The tool requires both `entityId` and `workspaceId` strings. It returns `Entity` with all `attributes`. Use it to check current state before `icg.entity-update` or `icg.edge-link`.

## icg.entity-get-parameters

- `entityId` (string, required).
- `workspaceId` (string, required).
- Both values are case-sensitive and must match the original registration.

## icg.entity-get-example

`icg.entity-get entityId="acme-api-api-prod" workspaceId="acme-api"` returns `{id, entityId, entityType, workspaceId, attributes, created_at, updated_at}`. Missing entity returns HTTP 404.

## icg.entity-get-errors

- Empty `entityId`: returns HTTP 400 `"entityId is required"`.
- Entity missing: returns HTTP 404 `"entity not found"`.
- Empty `workspaceId`: returns HTTP 400.

## icg.entity-get-antipatterns

Do not call `icg.entity-get` in a loop to list entities. Use `icg.entity-list` with filters. Do not confuse semantic `entityId` with internal database primary key `id`.

## icg.entity-update

`icg.entity-update` updates `attributes` on an existing entity. It requires `entityId` (string), `workspaceId` (string), and `attributes` (`map[string]string` with at least one pair). The merge overwrites existing keys, adds new keys, and keeps unmentioned keys. It returns the updated `Entity`.

## icg.entity-update-parameters

- `entityId` (string, required).
- `workspaceId` (string, required).
- `attributes` (`map[string]string`, required): at least one key-value pair. Pass an empty string to delete a key.

## icg.entity-update-example

`icg.entity-update entityId="acme-api-api-prod" workspaceId="acme-api" attributes={env:"staging",revision:"v2.3"}` merges the new values into existing `attributes`. It returns the entity with an updated `updated_at`.

## icg.entity-update-errors

- Missing `entityId`: returns HTTP 404.
- Empty `attributes`: returns HTTP 400 `"attributes must not be empty"`.
- Database error: returns HTTP 500.

## icg.entity-update-antipatterns

Do not replace all `attributes` without reading first via `icg.entity-get`. Merge is safe, but it keeps old keys silently when you omit them. Pass an empty string to delete keys explicitly.

## icg.entity-list

`icg.entity-list` returns registered graph entities. Optional filters are `workspaceId` (string) and `entityType` (string). Optional pagination uses `limit` (default 100) and `offset` (default 0). It returns an array of `Entity`. Use it to inventory the graph or check entities before creating edges.

## icg.entity-list-parameters

- `workspaceId` (string, optional): filters by source workspace.
- `entityType` (string, optional): filters by type.
- `limit` (int, optional): default 100, maximum 500.
- `offset` (int, optional): default 0.
- Combined filters use AND logic.

## icg.entity-list-example

`icg.entity-list workspaceId="acme-api" entityType="cloudrun-service"` returns all Cloud Run services in workspace `acme-api`. `icg.entity-list limit=50 offset=100` paginates results.

## icg.entity-list-errors

- `limit` greater than 500: returns HTTP 422 `"limit exceeds maximum of 500"`.
- Missing `entityType`: returns HTTP 200 with an empty array.
- Database error: returns HTTP 500.

## icg.entity-list-antipatterns

Do not call `icg.entity-list` without filters on large graphs. Use `workspaceId` and `entityType` to reduce output size. Do not confuse it with `icg.graph-view`, which returns the subgraph of one entity.

## icg.entity-delete

`icg.entity-delete` deletes an entity and all edges where it is source or target using Postgres `ON DELETE CASCADE`. It requires `entity_id` (string). It keeps the audit trail by emitting `EntityEvent{Op: deleted, Before: snapshot}` before physical deletion. It returns HTTP 204 No Content on success. Use it to clean up decommissioned or orphan entities that `icg.entity-update` cannot delete.

## icg.entity-delete-parameters

- `entity_id` (string, required): entity ID (same value as `"id"` in `icg.entity-register` and `icg.entity-get`).
- Deletion is immediate and cascades to dependent edges. There is no confirmation step or soft-delete.

## icg.entity-delete-example

`icg.entity-delete entity_id="acme-api-api-prod"` deletes the entity and all edges where it is `from_id` or `to_id`. It returns HTTP 204 with no body. Call `icg.entity-get id="acme-api-api-prod"` next to confirm HTTP 404.

## icg.entity-delete-errors

- Empty `entity_id`: returns HTTP 400 `"entity_id is required"`.
- Missing entity: returns HTTP 404.
- Database error: returns HTTP 500.

## icg.entity-delete-antipatterns

Do not delete entities that still represent live resources. Use `icg.entity-update` or wait for real decommissioning. Do not expect soft-delete or undo. The audit trail (`EntityEvent Op=deleted`) keeps the `"before"` snapshot for compliance, but physical deletion runs immediately.

## icg.edge-link

`icg.edge-link` creates a directional edge between two existing entities. It requires `fromEntityId`, `toEntityId`, `relationType` (must exist in catalog), and `workspaceId` (all strings). Optional `attributes` (`map[string]string`) stores metadata. Re-creating the same edge updates `attributes`. It returns the created `Edge`.

## icg.edge-link-parameters

- `fromEntityId` (string, required): source entity `entityId`.
- `toEntityId` (string, required): target entity `entityId`.
- `relationType` (string, required): must exist in the relation catalog.
- `workspaceId` (string, required).
- `attributes` (`map[string]string`, optional).

## icg.edge-link-example

`icg.edge-link fromEntityId="acme-api-api-prod" toEntityId="acme-api-db-prod" relationType="depends-on" workspaceId="acme-api"` creates the edge. It returns `{id, fromEntityId, toEntityId, relationType, workspaceId, attributes, created_at}`.

## icg.edge-link-errors

- Missing `fromEntityId` or `toEntityId`: returns HTTP 422 `"entity not found: <id>"`.
- Missing `relationType`: returns HTTP 422 `"relation type not found: <type>"`.
- Invalid `workspaceId`: returns HTTP 422.
- Database error: returns HTTP 500.

## icg.edge-link-antipatterns

Do not create edges before confirming both entities exist via `icg.entity-get`. Do not use ad-hoc `relationType` values without calling `icg.relation-register`. That causes an immediate HTTP 422.

## icg.graph-view

`icg.graph-view` returns the subgraph centered on one entity. It requires `entityId` (string) and `workspaceId` (string). Optional `depth` (int, default 1) expands neighbors across multiple hops. It returns `{entity, edges: [{from, to, relationType, attributes}], neighbors: [Entity]}`. Use it to inspect dependencies before deploy or compliance checks.

## icg.graph-view-parameters

- `entityId` (string, required).
- `workspaceId` (string, required).
- `depth` (int, optional): default 1, maximum 5. `depth=0` returns only the entity with no edges.

## icg.graph-view-example

`icg.graph-view entityId="acme-api-api-prod" workspaceId="acme-api" depth=2` returns the entity, incoming and outgoing edges up to 2 hops, and neighbor entities with `attributes`.

## icg.graph-view-errors

- Missing `entityId`: returns HTTP 404.
- `depth` greater than 5: returns HTTP 422 `"depth exceeds maximum of 5"`.
- Empty `workspaceId`: returns HTTP 400.

## icg.graph-view-antipatterns

Do not use high depth (4 or 5) on large graphs. High depth returns hundreds of entities and slows performance. Use `depth=1` for point checks and `depth=2` for first-degree impact checks.

## icg.diff

`icg.diff` compares the current ICG graph with a prior snapshot or an inferred IaC plan state. It requires `workspaceId` (string). Pass optional `snapshotId` (string) for a specific snapshot or `desde` (ISO8601 string) for a time diff. It returns `{added: [], removed: [], modified: []}`. Use it to detect drift before `icg.compliance-eval`.

## icg.diff-parameters

- `workspaceId` (string, required).
- `snapshotId` (string, optional): ID of a saved snapshot.
- `desde` (string, ISO8601, optional): compares against the graph state at that time.
- If you omit both, the tool compares against the latest workspace snapshot.

## icg.diff-example

`icg.diff workspaceId="acme-api" desde="2026-06-01T00:00:00Z"` returns all entities and edges added, removed, or modified since June 1, 2026 in workspace `acme-api`.

## icg.diff-errors

- Missing `workspaceId`: returns HTTP 404.
- Missing `snapshotId`: returns HTTP 404 `"snapshot not found"`.
- Invalid `desde` format: returns HTTP 422 `"invalid time format"`.
- Database error: returns HTTP 500.

## icg.diff-antipatterns

Do not use `icg.diff` for real-time monitoring. Call it only before deployments or scheduled assessments. Do not confuse it with `icg.test-drift`, which compares the ICG graph against real GCP state.
