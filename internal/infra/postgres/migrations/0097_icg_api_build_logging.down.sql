-- 0097 down: remove API Services / Cloud Build / Cloud Logging entity types.
UPDATE icg_relation_types SET from_types = array_remove(from_types, 'cloud_build_trigger') WHERE id = 'triggers';
UPDATE icg_relation_types SET from_types = array_remove(from_types, 'log_sink') WHERE id = 'uses';

DELETE FROM icg_entity_types WHERE id IN ('api_service', 'cloud_build_trigger', 'log_sink');
