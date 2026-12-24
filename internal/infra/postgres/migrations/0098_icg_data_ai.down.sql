-- 0098 down: remove Firestore / Vertex AI / Atlas entity types.
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'firestore_database') WHERE id = 'uses';
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'vertex_endpoint') WHERE id = 'uses';
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'atlas_cluster') WHERE id = 'uses';
UPDATE icg_relation_types SET from_types = array_remove(from_types, 'atlas_cluster') WHERE id = 'uses';

DELETE FROM icg_entity_types WHERE id IN ('firestore_database', 'vertex_endpoint', 'atlas_cluster');
