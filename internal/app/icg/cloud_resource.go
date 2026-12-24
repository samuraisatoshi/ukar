package icgapp

import "context"

// Cloud resource kinds the lister understands. Values equal the ICG type_ids so
// the W2 mapper (CD-1104) maps CloudResource.Kind -> Entity.TypeID 1:1.
const (
	KindService            = "service" // Cloud Run service (canonical ICG type, seed 0087)
	KindBucket             = "bucket"
	KindServiceAccount     = "service_account"
	KindSecret             = "secret"
	KindConfigParam        = "config_param" // Parameter Manager param (global location)
	KindPubSubTopic        = "pubsub_topic"
	KindCloudFunction      = "cloud_function"
	KindWorkflow           = "workflow"
	KindPubSubSubscription = "pubsub_subscription"
	KindCloudSchedulerJob  = "cloud_scheduler_job"
	KindCloudTasksQueue    = "cloud_tasks_queue"
	KindVPCConnector       = "vpc_connector"
	KindFirewallRule       = "firewall_rule"
	KindLoadBalancer       = "load_balancer"
	KindBackendService     = "backend_service"
	KindWAFPolicy          = "waf_policy"
	KindRedis              = "redis" // Memorystore (private); discovery via import/CAI (lister needs --region)
	KindAPIService         = "api_service"
	KindCloudBuildTrigger  = "cloud_build_trigger"
	KindLogSink            = "log_sink"
	KindFirestoreDatabase  = "firestore_database"
	KindBigQueryDataset    = "bigquery_dataset" // discovery via import/CAI (no native gcloud list)
	KindVertexEndpoint     = "vertex_endpoint"  // discovery via import/CAI (lister needs --region)
	KindAtlasCluster       = "atlas_cluster"    // external provider; discovery via import (Atlas API is follow-up)
	// Firebase types discover via import/CAI only (firebase-CLI, not gcloud); none live-listed.
	KindFirebaseHostingSite = "firebase_hosting_site"
	KindFirebaseApp         = "firebase_app"
	KindFirebaseAuth        = "firebase_auth"
)

// gcpSupportedKinds is the ordered set enumerated when no explicit filter is given.
// Note: vpc_connector is intentionally excluded from the live lister (gcloud
// requires --region); it is still discoverable via import-from-state/CAI.
var gcpSupportedKinds = []string{
	KindService, KindCloudFunction, KindWorkflow, KindBucket, KindServiceAccount, KindSecret,
	KindConfigParam,
	KindPubSubTopic, KindPubSubSubscription, KindCloudSchedulerJob, KindCloudTasksQueue,
	KindFirewallRule, KindLoadBalancer, KindBackendService, KindWAFPolicy,
	KindAPIService, KindCloudBuildTrigger, KindLogSink, KindFirestoreDatabase,
}

// CloudResource is a provider-agnostic, normalized view of a live infra resource
// discovered from a cloud account.
type CloudResource struct {
	Kind     string            `json:"kind"`
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Region   string            `json:"region,omitempty"`
	Project  string            `json:"project,omitempty"`
	Labels   map[string]string `json:"labels,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// CloudResourceLister enumerates live resources from a cloud provider. The GCP
// and AWS (CD-1109) implementations share this port so icg.discover can accept a
// provider without branching on cloud-specific logic.
type CloudResourceLister interface {
	ListResources(ctx context.Context, project string, kinds []string) ([]CloudResource, error)
	Provider() string
}

// resolveKinds returns the requested kinds intersected with the supported set,
// or all supported kinds when the request is empty.
func resolveKinds(requested, supported []string) []string {
	if len(requested) == 0 {
		return supported
	}
	set := make(map[string]bool, len(supported))
	for _, k := range supported {
		set[k] = true
	}
	var out []string
	for _, k := range requested {
		if set[k] {
			out = append(out, k)
		}
	}
	return out
}
