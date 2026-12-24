UPDATE icg_relation_types SET to_types = array_remove(to_types, 'subnet') WHERE id = 'uses';
UPDATE icg_relation_types SET from_types = array_remove(from_types, 'compute_instance') WHERE id = 'uses';
DELETE FROM icg_entity_types WHERE id = 'compute_instance';
