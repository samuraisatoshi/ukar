-- 0099 down: remove Firebase entity types.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['firebase_hosting_site','firebase_auth','firebase_analytics','firebase_crashlytics','firebase_app'] LOOP
    UPDATE icg_relation_types SET to_types = array_remove(to_types, t) WHERE id = 'uses';
  END LOOP;
END $$;
UPDATE icg_relation_types SET from_types = array_remove(from_types, 'firebase_app') WHERE id = 'uses';

DELETE FROM icg_entity_types WHERE id IN ('firebase_hosting_site','firebase_app','firebase_auth','firebase_analytics','firebase_crashlytics');
