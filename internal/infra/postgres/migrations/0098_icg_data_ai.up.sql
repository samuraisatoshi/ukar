-- 0098 (EP-114 W-Data+AI): Firestore, Vertex AI, MongoDB Atlas entity types.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('firestore_database', 'Firestore Database', '{"project"}'),
    ('vertex_endpoint', 'Vertex AI Endpoint', '{"project"}'),
    ('atlas_cluster', 'MongoDB Atlas Cluster', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- consumers 'uses' data/AI stores (firestore/bigquery/vertex/atlas).
UPDATE icg_relation_types SET to_types = array_append(to_types, 'firestore_database')
    WHERE id = 'uses' AND NOT ('firestore_database' = ANY(to_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'bigquery_dataset')
    WHERE id = 'uses' AND NOT ('bigquery_dataset' = ANY(to_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'vertex_endpoint')
    WHERE id = 'uses' AND NOT ('vertex_endpoint' = ANY(to_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'atlas_cluster')
    WHERE id = 'uses' AND NOT ('atlas_cluster' = ANY(to_types));

-- GCP<->Atlas integration: an Atlas cluster reaches a GCP VPC via peering/privatelink.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'atlas_cluster')
    WHERE id = 'uses' AND NOT ('atlas_cluster' = ANY(from_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'vpc')
    WHERE id = 'uses' AND NOT ('vpc' = ANY(to_types));
