DELETE FROM icg_policies WHERE id = 'private-resource-requires-connector';
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'redis') WHERE id = 'uses';
DELETE FROM icg_entity_types WHERE id = 'redis';
