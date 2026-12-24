-- 0096 (EP-115 W3): Redis (Memorystore, private) type + reachability policy.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('redis', 'Memorystore Redis (private)', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- consumers may 'uses' redis.
UPDATE icg_relation_types SET to_types = array_append(to_types, 'redis')
    WHERE id = 'uses' AND NOT ('redis' = ANY(to_types));

-- Reachability: any entity that uses a private redis must also attach a
-- vpc_connector (same VPC) or Cloud Run has no route to the private range —
-- the exact class of the qa deploy failure. Evaluated by the ICG evaluator
-- (check=requires_connector); a violation closes the gate before apply.
INSERT INTO icg_policies (id, domain, severity, rule, description) VALUES
(
    'private-resource-requires-connector',
    'networking',
    'violation',
    '{"check":"requires_connector","to_type":"redis","via_type":"vpc_connector","message":"consumidor de redis privado deve anexar um vpc_connector (mesmo VPC) senao nao alcanca o range privado"}',
    'Todo service/worker que usa um Memorystore Redis privado deve anexar um vpc_connector; sem ele o Cloud Run nao tem rota para o range privado.'
)
ON CONFLICT (id) DO NOTHING;
