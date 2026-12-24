-- Migration 0087 rollback: remove ICG foundation tables in FK-safe order.

DELETE FROM icg_compliance_runs;
DELETE FROM icg_session_markers;
DELETE FROM icg_gates;
DELETE FROM icg_edges;
DELETE FROM icg_entities;
DELETE FROM icg_relation_types;
DELETE FROM icg_entity_types;

DROP TABLE IF EXISTS icg_compliance_runs;
DROP TABLE IF EXISTS icg_session_markers;
DROP TABLE IF EXISTS icg_gates;
DROP TABLE IF EXISTS icg_edges;
DROP TABLE IF EXISTS icg_entities;
DROP TABLE IF EXISTS icg_relation_types;
DROP TABLE IF EXISTS icg_entity_types;
