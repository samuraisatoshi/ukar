package icgapp

// manifest_entity_type.go — CD-DEPLOY-DERIVE-STATIC-SITE: the rule that gives a manifest its entity type.
// The derivation, the retire and the audit use it. Spec: 11-Domain-Reference/CD-DEPLOY-DERIVE-STATIC-SITE-spec.

// TypeFirebaseHostingSite is the entity type of a static site.
const TypeFirebaseHostingSite = KindFirebaseHostingSite

// WorkloadStaticSite is the workload_type of a static site (deploy.WorkloadStaticSite, kept equal by a test).
const WorkloadStaticSite = "static-site"

// ManifestEntityType gives the entity type of a manifest. A static site gets firebase_hosting_site.
// Every other workload type, an empty one and an unknown one included, gets service.
func ManifestEntityType(workloadType string) string {
	if workloadType == WorkloadStaticSite {
		return TypeFirebaseHostingSite
	}
	return TypeService
}

// ManifestEntityID gives the id of the entity of a manifest.
func ManifestEntityID(env, workloadType, service string) string {
	return EntityID(env, ManifestEntityType(workloadType), service)
}

// ManifestEntityIDs gives every id that can hold the entity of a manifest, the current one first.
// A static site may also have the legacy service entity that an old derivation made.
func ManifestEntityIDs(env, workloadType, service string) []string {
	ids := []string{ManifestEntityID(env, workloadType, service)}
	if legacy := EntityID(env, TypeService, service); legacy != ids[0] {
		ids = append(ids, legacy)
	}
	return ids
}
