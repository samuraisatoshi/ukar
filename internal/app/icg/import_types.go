package icgapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ImportSource identifies a structured discovery source consumed by
// Service.ImportFromState.
type ImportSource string

const (
	SourceTerraform ImportSource = "terraform"
	SourceCAI       ImportSource = "cai"
)

// DiffItem describes one entity in an import diff.
type DiffItem struct {
	ID     string `json:"id"`
	TypeID string `json:"type_id"`
	Name   string `json:"name"`
}

// ImportResult is the structured output of icg.import-from-state. In dry-run
// mode Persisted is false and the New/Updated/Unchanged tallies describe what
// would change; a real run persists the entities and sets Persisted=true.
type ImportResult struct {
	Source       string     `json:"source"`
	Env          string     `json:"env"`
	Parsed       int        `json:"parsed"`
	New          []DiffItem `json:"new"`
	Updated      []DiffItem `json:"updated"`
	Unchanged    int        `json:"unchanged"`
	TypesSkipped []string   `json:"types_skipped,omitempty"`
	Persisted    bool       `json:"persisted"`
}

// StateParser turns a structured state document into ICG entities for an env.
// Resource kinds without an ICG type mapping are returned in skipped so the
// caller can surface them without failing the whole import.
type StateParser interface {
	Parse(data []byte, env string) (entities []icg.Entity, skipped []string, err error)
}

// tfTypeToICG maps Terraform managed resource types to ICG type_ids. Aligned
// with supportedDriftTypes (bucket, service_account, network, subnet, secret)
// and extended for the EP-112 discovery targets (Cloud Run, Cloud SQL, Pub/Sub).
var tfTypeToICG = map[string]string{
	"google_storage_bucket":           "bucket",
	"google_service_account":          "service_account",
	"google_compute_network":          "vpc",
	"google_compute_subnetwork":       "subnet",
	"google_secret_manager_secret":    "secret",
	"google_cloud_run_v2_service":     "service",
	"google_cloud_run_service":        "service",
	"google_pubsub_topic":             "pubsub_topic",
	"google_cloudfunctions2_function": "cloud_function",
	"google_cloudfunctions_function":  "cloud_function",
	"google_workflows_workflow":       "workflow",
	"google_pubsub_subscription":      "pubsub_subscription",
	"google_cloud_scheduler_job":      "cloud_scheduler_job",
	"google_cloud_tasks_queue":        "cloud_tasks_queue",
	"google_vpc_access_connector":     "vpc_connector",
	"google_compute_firewall":         "firewall_rule",
	"google_compute_url_map":          "load_balancer",
	"google_compute_backend_service":  "backend_service",
	"google_compute_security_policy":  "waf_policy",
	"google_redis_instance":           "redis",
	"google_project_service":          "api_service",
	"google_cloudbuild_trigger":       "cloud_build_trigger",
	"google_logging_project_sink":     "log_sink",
	"google_bigquery_dataset":         "bigquery_dataset",
	"google_firestore_database":       "firestore_database",
	"google_vertex_ai_endpoint":       "vertex_endpoint",
	"mongodbatlas_advanced_cluster":   "atlas_cluster",
	"mongodbatlas_cluster":            "atlas_cluster",
	"google_firebase_hosting_site":    "firebase_hosting_site",
	"google_firebase_web_app":         "firebase_app",
	"google_firebase_android_app":     "firebase_app",
	"google_firebase_apple_app":       "firebase_app",
	"google_identity_platform_config": "firebase_auth",
	// CD-1139: reserved/NAT IPs (acme-api findings) — all reserved addresses map to
	// the `nat` type carrying metadata.address (CLOUD_NAT_IP value-source, CD-1138).
	"google_compute_router_nat":            "nat",
	"google_compute_address":               "nat",
	"google_compute_global_address":        "nat",
	"google_secret_manager_secret_version": "secret",
	"google_artifact_registry_repository":  "artifact_registry",
}

// caiTypeToICG maps GCP Cloud Asset Inventory asset_type values to ICG type_ids.
var caiTypeToICG = map[string]string{
	"storage.googleapis.com/Bucket":          "bucket",
	"iam.googleapis.com/ServiceAccount":      "service_account",
	"compute.googleapis.com/Network":         "vpc",
	"compute.googleapis.com/Subnetwork":      "subnet",
	"secretmanager.googleapis.com/Secret":    "secret",
	"run.googleapis.com/Service":             "service",
	"pubsub.googleapis.com/Topic":            "pubsub_topic",
	"cloudfunctions.googleapis.com/Function": "cloud_function",
	"workflows.googleapis.com/Workflow":      "workflow",
	"pubsub.googleapis.com/Subscription":     "pubsub_subscription",
	"cloudscheduler.googleapis.com/Job":      "cloud_scheduler_job",
	"cloudtasks.googleapis.com/Queue":        "cloud_tasks_queue",
	"vpcaccess.googleapis.com/Connector":     "vpc_connector",
	"compute.googleapis.com/Firewall":        "firewall_rule",
	"compute.googleapis.com/UrlMap":          "load_balancer",
	"compute.googleapis.com/BackendService":  "backend_service",
	"compute.googleapis.com/SecurityPolicy":  "waf_policy",
	"redis.googleapis.com/Instance":          "redis",
	"serviceusage.googleapis.com/Service":    "api_service",
	"cloudbuild.googleapis.com/BuildTrigger": "cloud_build_trigger",
	"logging.googleapis.com/LogSink":         "log_sink",
	"bigquery.googleapis.com/Dataset":        "bigquery_dataset",
	"firestore.googleapis.com/Database":      "firestore_database",
	"aiplatform.googleapis.com/Endpoint":     "vertex_endpoint",
	"firebasehosting.googleapis.com/Site":    "firebase_hosting_site",
	"firebase.googleapis.com/WebApp":         "firebase_app",
	"firebase.googleapis.com/AndroidApp":     "firebase_app",
	"firebase.googleapis.com/IOSApp":         "firebase_app",
	"identitytoolkit.googleapis.com/Config":  "firebase_auth",
	// CD-1139: reserved addresses → nat; secret versions → secret; AR repos.
	"compute.googleapis.com/Address":             "nat",
	"compute.googleapis.com/GlobalAddress":       "nat",
	"secretmanager.googleapis.com/SecretVersion": "secret",
	"artifactregistry.googleapis.com/Repository": "artifact_registry",
}

// metaKeys are the attribute keys preserved into Entity.Metadata when present.
// Both Terraform (snake_case) and CAI (camelCase) variants are listed.
var metaKeys = []string{"project", "projectId", "project_id", "location", "region", "self_link", "selfLink"}

// deriveEntityID builds a deterministic, collision-resistant entity ID from the
// identity triple. Because names may carry '/', '@' and other separators, a
// composite key that is not a clean slug is hashed — the same (env,type,name)
// always yields the same ID so re-imports upsert instead of duplicating.
func deriveEntityID(env, typeID, name string) string {
	raw := fmt.Sprintf("%s:%s:%s", env, typeID, name)
	if isCleanID(raw) {
		return raw
	}
	sum := sha256.Sum256([]byte(raw))
	return fmt.Sprintf("%s:%s:%s", env, typeID, hex.EncodeToString(sum[:8]))
}

func isCleanID(s string) bool {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.', r == ':':
		default:
			return false
		}
	}
	return true
}

// normalizeName reduces a fully-qualified resource name to its last path
// segment (e.g. "projects/p/secrets/db-pass" -> "db-pass"), matching the
// canonical names icg.test-drift compares against. Plain names pass through.
func normalizeName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "/"); i >= 0 && i < len(name)-1 {
		return name[i+1:]
	}
	return name
}

// strAttr extracts a string attribute from a raw-JSON attribute map. Values are
// decoded as JSON strings; non-string or absent keys yield "".
func strAttr(attrs map[string]json.RawMessage, key string) string {
	raw, ok := attrs[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// extractMeta returns a compact JSON object with the metaKeys present in attrs.
// Always returns valid JSON ("{}" when nothing matched).
func extractMeta(attrs map[string]json.RawMessage) json.RawMessage {
	picked := make(map[string]json.RawMessage)
	for _, k := range metaKeys {
		if v, ok := attrs[k]; ok {
			picked[k] = v
		}
	}
	if len(picked) == 0 {
		return json.RawMessage("{}")
	}
	out, err := json.Marshal(picked)
	if err != nil {
		return json.RawMessage("{}")
	}
	return out
}

// diffItem projects an entity into a DiffItem.
func diffItem(e icg.Entity) DiffItem {
	return DiffItem{ID: e.ID, TypeID: e.TypeID, Name: e.Name}
}

// entityChanged reports whether the imported entity diverges from the stored
// one in name or metadata (order-insensitive JSON comparison).
func entityChanged(stored, imported icg.Entity) bool {
	if stored.Name != imported.Name {
		return true
	}
	return !metadataEqual(stored.Metadata, imported.Metadata)
}

func metadataEqual(a, b json.RawMessage) bool {
	var av, bv interface{}
	aErr := json.Unmarshal(nonEmptyJSON(a), &av)
	bErr := json.Unmarshal(nonEmptyJSON(b), &bv)
	if aErr != nil || bErr != nil {
		return string(a) == string(b)
	}
	return reflect.DeepEqual(av, bv)
}

func nonEmptyJSON(r json.RawMessage) []byte {
	if len(r) == 0 {
		return []byte("null")
	}
	return r
}

// stringSet is a small insertion-order-agnostic set with a sorted slice view.
type stringSet struct {
	m map[string]struct{}
}

func newStringSet() *stringSet { return &stringSet{m: map[string]struct{}{}} }

func (s *stringSet) add(v string) {
	if v == "" {
		return
	}
	s.m[v] = struct{}{}
}

func (s *stringSet) slice() []string {
	if len(s.m) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.m))
	for k := range s.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
