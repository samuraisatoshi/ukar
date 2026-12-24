-- 0101 (CD-1138, EP-114): Cloud NAT egress IP entity type.
-- The value-source catalog already references it (CLOUD_NAT_IP <- nat.address,
-- internal/domain/icg/value_source.go:29), but the type was missing from the
-- catalog, so icg_entity-register type_id='nat' returned 400 "unknown type_id"
-- (validated against icg_entity_types in internal/app/icg/service.go:59). A `nat`
-- entity models a reserved egress/NAT IP (google_compute_router_nat / _address)
-- carrying metadata.address = the reserved IP.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('nat', 'Cloud NAT egress IP', '{"vpc","project"}')
ON CONFLICT (id) DO NOTHING;

-- Consumers 'use' the NAT egress IP (e.g., outbound IP allowlisting), mirroring
-- the redis/vpc_connector pattern in prior ICG migrations.
UPDATE icg_relation_types SET to_types = array_append(to_types, 'nat')
    WHERE id = 'uses' AND NOT ('nat' = ANY(to_types));
