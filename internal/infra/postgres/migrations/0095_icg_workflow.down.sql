UPDATE icg_relation_types SET from_types = array_remove(from_types, 'workflow') WHERE id IN ('uses', 'triggers');
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'workflow') WHERE id = 'triggers';
DELETE FROM icg_entity_types WHERE id = 'workflow';
