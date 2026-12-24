package icgapp

// CategoryOther is returned by Category for any type_id absent from
// entityCategory — including types registered dynamically at runtime via
// icg.type-register, which never enter this static map. Deliberate: the
// viewer's grouped view must never fail or hide an entity just because its
// type predates a taxonomy update.
const CategoryOther = "other"

// entityCategory maps every type_id seeded across the ICG foundation
// migrations (0087, 0094-0099, 0101) to a horizontal taxonomy group for the
// CMDB-style viewer's grouped-by-category view — orthogonal to
// EntityType.ParentTypes, which encodes vertical (parent-child) hierarchy,
// not category.
var entityCategory = map[string]string{
	// compute — runtime workloads and schedulers.
	"service":             "compute", // Cloud Run
	"cloud_function":      "compute",
	"workflow":            "compute",
	"cloud_scheduler_job": "compute",
	"cloud_tasks_queue":   "compute",
	"vertex_endpoint":     "compute",

	// storage — durable object/artifact storage.
	"bucket":                "storage",
	"artifact_registry":     "storage",
	"firebase_hosting_site": "storage",

	// network — VPC and traffic-shaping resources.
	"vpc":             "network",
	"subnet":          "network",
	"vpc_connector":   "network",
	"firewall_rule":   "network",
	"load_balancer":   "network",
	"backend_service": "network",
	"nat":             "network",

	// iam — identity and secrets.
	"service_account": "iam",
	"secret":          "iam",
	"firebase_auth":   "iam",

	// data — managed databases and analytics stores.
	"bigquery_dataset":   "data",
	"firestore_database": "data",
	"atlas_cluster":      "data",
	"redis":              "data",

	// messaging — async pub/sub.
	"pubsub_topic":        "messaging",
	"pubsub_subscription": "messaging",

	// security.
	"waf_policy": "security",

	// other — scoping containers, config, CI/CD, and telemetry: not
	// individually clickable infra resources.
	"environment":          CategoryOther,
	"project":              CategoryOther,
	"config_param":         CategoryOther,
	"api_service":          CategoryOther,
	"cloud_build_trigger":  CategoryOther,
	"log_sink":             CategoryOther,
	"firebase_app":         CategoryOther,
	"firebase_analytics":   CategoryOther,
	"firebase_crashlytics": CategoryOther,
}

// Category returns the taxonomy group for typeID, used by the ICG viewer's
// grouped-by-category view. Unknown type_ids (including ones registered
// dynamically via icg.type-register) fall back to CategoryOther rather than
// an error.
func Category(typeID string) string {
	if cat, ok := entityCategory[typeID]; ok {
		return cat
	}
	return CategoryOther
}
