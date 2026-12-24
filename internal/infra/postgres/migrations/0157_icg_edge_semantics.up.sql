-- 0157 (CD-ICG-RELATION-REFINE): edge semantics and identity grants as views over existing rows. No edge, type or row changes.
-- Rules: obsidian-vault/12-Scope-Docs/CD-ICG-RELATION-REFINE.md. The targets rows equal relation_targets in internal/ontology/tbox.yaml.
CREATE TABLE IF NOT EXISTS icg_relation_targets (
    semantic    TEXT NOT NULL REFERENCES icg_relation_classes(id),
    target_kind TEXT NOT NULL CHECK (target_kind IN ('type', 'class')),
    target_id   TEXT NOT NULL,
    PRIMARY KEY (semantic, target_kind, target_id)
);

INSERT INTO icg_relation_targets (semantic, target_kind, target_id) VALUES
    ('runs_as', 'type', 'service_account'),
    ('reads_secret', 'type', 'secret'),
    ('connects_via', 'class', 'network_boundary'),
    ('accesses_data', 'class', 'datastore')
ON CONFLICT DO NOTHING;

CREATE OR REPLACE VIEW icg_edge_semantics AS
WITH RECURSIVE type_ancestors (type_id, class_id) AS (
    SELECT type_id, class_id FROM icg_type_classes
    UNION
    SELECT a.type_id, c.parent_id
    FROM type_ancestors a JOIN icg_classes c ON c.id = a.class_id
    WHERE c.parent_id IS NOT NULL
)
SELECT e.workspace_id, e.id AS edge_id, rt.semantic, 'tbox'::text AS source
FROM icg_edges e
JOIN icg_entities t ON t.workspace_id = e.workspace_id AND t.id = e.to_id
JOIN icg_relation_classes rc ON rc.parent_relation = e.relation_type
JOIN icg_relation_targets rt ON rt.semantic = rc.id
WHERE (rt.target_kind = 'type' AND rt.target_id = t.type_id)
   OR (rt.target_kind = 'class' AND EXISTS (
        SELECT 1 FROM type_ancestors a WHERE a.type_id = t.type_id AND a.class_id = rt.target_id));

-- A grant comes from Manifest.IAM. The deploy renderer binds it on the workload of the manifest, so the scope is service.
-- An entity id is set only when exactly one entity matches. Otherwise it is NULL and the member text stays.
CREATE OR REPLACE VIEW icg_identity_grants AS
SELECT m.workspace_id,
       m.env,
       m.service AS workload,
       b->>'Member' AS member,
       CASE WHEN strpos(b->>'Member', ':') > 0 THEN split_part(b->>'Member', ':', 1) ELSE '' END AS member_kind,
       g.member_name,
       (SELECT min(i.id) FROM icg_entities i
         WHERE i.workspace_id = m.workspace_id AND i.env = m.env AND i.type_id = 'service_account'
           AND (i.metadata->>'email' = g.member_name OR i.name = g.member_name)
        HAVING count(*) = 1) AS identity_entity_id,
       (SELECT min(w.id) FROM icg_entities w
         WHERE w.workspace_id = m.workspace_id AND w.env = m.env AND w.name = m.service
           AND w.type_id IN ('service', 'firebase_hosting_site')
        HAVING count(*) = 1) AS resource_entity_id,
       'service'::text AS scope,
       b->>'Role' AS role,
       'manifest'::text AS source
FROM deploy_manifests m
CROSS JOIN LATERAL jsonb_array_elements(
    CASE WHEN jsonb_typeof(m.payload->'IAM') = 'array' THEN m.payload->'IAM' ELSE '[]'::jsonb END) AS b
CROSS JOIN LATERAL (SELECT CASE WHEN strpos(b->>'Member', ':') > 0
                                THEN substr(b->>'Member', strpos(b->>'Member', ':') + 1)
                                ELSE b->>'Member' END AS member_name) AS g;
