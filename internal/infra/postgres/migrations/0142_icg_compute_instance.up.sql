-- 0142 (CD-ICG-COMPUTE-INSTANCE-GPU-TYPE): Compute Engine VM entity type,
-- registrado via migração versionada — nunca via icg.type-register ad-hoc
-- (o mesmo anti-padrão corrigido em CD-ICG-CLOUDRUNJOB-HARDCODED-SA pro
-- template, aqui aplicado ao catálogo de tipos). Segue o padrão de
-- 0094_icg_cloud_function.

INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('compute_instance', 'Compute Engine Instance', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- compute_instance usa service_account (identidade da VM) e pode anexar a
-- um subnet (rede) ou vpc (quando sem subnet explícito) — reaproveita a
-- relação genérica "uses" já usada por service/cloud_function, em vez de
-- inventar uma relação nova.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'compute_instance')
    WHERE id = 'uses' AND NOT ('compute_instance' = ANY(from_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'subnet')
    WHERE id = 'uses' AND NOT ('subnet' = ANY(to_types));
