UPDATE icg_relation_types SET from_types = array_remove(from_types, 'firebase_hosting_site') WHERE id = 'uses';
