-- 0097 (EP-114 W-support): API Services, Cloud Build, Cloud Logging entity types.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('api_service', 'Enabled Google API Service', '{"project"}'),
    ('cloud_build_trigger', 'Cloud Build Trigger', '{"project"}'),
    ('log_sink', 'Cloud Logging Sink', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- cloud_build_trigger triggers services/functions (build -> deploy).
UPDATE icg_relation_types SET from_types = array_append(from_types, 'cloud_build_trigger')
    WHERE id = 'triggers' AND NOT ('cloud_build_trigger' = ANY(from_types));

-- log_sink routes logs to a destination (bucket/bigquery/topic): models as `uses`.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'log_sink')
    WHERE id = 'uses' AND NOT ('log_sink' = ANY(from_types));
