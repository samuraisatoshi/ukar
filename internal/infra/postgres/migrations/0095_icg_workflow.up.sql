-- 0095 (EP-114 W1b): Google Workflows entity type + relation coverage.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('workflow', 'Google Workflow', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- workflow uses SAs/secrets; triggers services/functions/topics; is trigger target.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'workflow')
    WHERE id = 'uses' AND NOT ('workflow' = ANY(from_types));
UPDATE icg_relation_types SET from_types = array_append(from_types, 'workflow')
    WHERE id = 'triggers' AND NOT ('workflow' = ANY(from_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'workflow')
    WHERE id = 'triggers' AND NOT ('workflow' = ANY(to_types));
