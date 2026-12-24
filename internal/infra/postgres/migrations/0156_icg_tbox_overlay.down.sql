-- 0156 down (CD-ICG-SUBSUMPTION). The entity foreign key refuses the delete of a type that an entity still uses.
DROP TABLE IF EXISTS icg_relation_classes;
DROP TABLE IF EXISTS icg_type_classes;
DROP TABLE IF EXISTS icg_classes;
DELETE FROM icg_entity_types WHERE id IN ('cloud_sql_instance', 'firebase_rtdb', 'firebase_storage');
