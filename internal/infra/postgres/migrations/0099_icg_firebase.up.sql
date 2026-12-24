-- 0099 (EP-114 W-Firebase): Firebase Hosting/App/Auth + Analytics/Crashlytics.
-- Provisionable (TF/CAI/template): firebase_hosting_site, firebase_app, firebase_auth.
-- Capability (SDK-integrated, no IaC resource): firebase_analytics, firebase_crashlytics.
INSERT INTO icg_entity_types (id, label, parent_types) VALUES
    ('firebase_hosting_site', 'Firebase Hosting Site', '{"project"}'),
    ('firebase_app', 'Firebase App (web/android/ios)', '{"project"}'),
    ('firebase_auth', 'Firebase Auth (Identity Platform)', '{"project"}'),
    ('firebase_analytics', 'Firebase Analytics (SDK)', '{"project"}'),
    ('firebase_crashlytics', 'Firebase Crashlytics (SDK)', '{"project"}')
ON CONFLICT (id) DO NOTHING;

-- consumers/apps 'uses' Firebase capabilities.
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['firebase_hosting_site','firebase_auth','firebase_analytics','firebase_crashlytics'] LOOP
    UPDATE icg_relation_types SET to_types = array_append(to_types, t)
      WHERE id = 'uses' AND NOT (t = ANY(to_types));
  END LOOP;
END $$;

-- firebase_app is both a consumer (uses auth/analytics/crashlytics/hosting) and a target.
UPDATE icg_relation_types SET from_types = array_append(from_types, 'firebase_app')
    WHERE id = 'uses' AND NOT ('firebase_app' = ANY(from_types));
UPDATE icg_relation_types SET to_types = array_append(to_types, 'firebase_app')
    WHERE id = 'uses' AND NOT ('firebase_app' = ANY(to_types));
