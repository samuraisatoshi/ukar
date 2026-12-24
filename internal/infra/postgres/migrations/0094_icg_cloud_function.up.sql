-- 0094 (EP-114 W1a): Cloud Functions (gen2) entity type + relation coverage.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('cloud_function', 'Cloud Function (gen2)', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- cloud_function consumes SAs/secrets/topics/buckets (uses), publishes to topics,
-- and can be a trigger target. Idempotent array extensions.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'cloud_function')
    WHERE id = 'uses' AND NOT ('cloud_function' = ANY(from_types));
UPDATE icg_relation_types SET from_types = array_append(from_types, 'cloud_function')
    WHERE id = 'publishes-to' AND NOT ('cloud_function' = ANY(from_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'cloud_function')
    WHERE id = 'triggers' AND NOT ('cloud_function' = ANY(to_types));
