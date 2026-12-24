UPDATE icg_relation_types SET from_types = array_remove(from_types, 'cloud_function') WHERE id IN ('uses', 'publishes-to');
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'cloud_function') WHERE id = 'triggers';
DELETE FROM icg_entity_types WHERE id = 'cloud_function';
