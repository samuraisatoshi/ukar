-- 0153 (CD-DEPLOY-DERIVE-STATIC-SITE): a static site is an entity of type firebase_hosting_site.
-- It uses secrets and config params like a service, so the relation uses may start from it.
-- Migration 0099 added the type as a target of uses only. The extension is idempotent.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'firebase_hosting_site')
    WHERE id = 'uses' AND NOT ('firebase_hosting_site' = ANY(from_types));
