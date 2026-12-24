-- 0101 down (CD-1138): remove the Cloud NAT egress IP entity type.
UPDATE icg_relation_types SET to_types = array_remove(to_types, 'nat') WHERE id = 'uses';
DELETE FROM icg_entity_types WHERE id = 'nat';
