package icgapp

import (
	"encoding/json"
	"fmt"
	"net/url"
)

// consoleBase is the fixed GCP web console host every deep link is built on.
const consoleBase = "https://console.cloud.google.com"

// ConsoleURL builds a deep link into the GCP web console for the given
// entity, when enough data is available. Only type_ids with a reliable,
// per-object console detail page are covered (CD-ICG-VIEWER-GCP-CONSOLE-LINKS
// scope doc) — everything else, plus any covered type missing its required
// project/region, returns ok=false rather than a guessed or broken URL. This
// is the deliberate v1-degraded scope agreed with the user: link only when
// the data already supports it, never touch the discovery pipeline here.
func ConsoleURL(typeID string, metadata json.RawMessage, name string) (string, bool) {
	project, region := extractProjectRegion(metadata)
	if project == "" || name == "" {
		return "", false
	}

	p := url.QueryEscape(project)
	n := url.PathEscape(name)

	switch typeID {
	case "service": // Cloud Run
		if region == "" {
			return "", false
		}
		return fmt.Sprintf("%s/run/detail/%s/%s/metrics?project=%s", consoleBase, url.PathEscape(region), n, p), true
	case "cloud_function":
		if region == "" {
			return "", false
		}
		return fmt.Sprintf("%s/functions/details/%s/%s?project=%s", consoleBase, url.PathEscape(region), n, p), true
	case "bucket":
		return fmt.Sprintf("%s/storage/browser/%s?project=%s", consoleBase, n, p), true
	case "pubsub_topic":
		return fmt.Sprintf("%s/cloudpubsub/topic/detail/%s?project=%s", consoleBase, n, p), true
	case "pubsub_subscription":
		return fmt.Sprintf("%s/cloudpubsub/subscription/detail/%s?project=%s", consoleBase, n, p), true
	case "cloud_tasks_queue":
		if region == "" {
			return "", false
		}
		return fmt.Sprintf("%s/cloudtasks/queue/%s/%s?project=%s", consoleBase, url.PathEscape(region), n, p), true
	case "bigquery_dataset":
		return fmt.Sprintf("%s/bigquery?project=%s&p=%s&d=%s&page=dataset", consoleBase, p, p, url.QueryEscape(name)), true
	case "vpc":
		return fmt.Sprintf("%s/networking/networks/details/%s?project=%s", consoleBase, n, p), true
	case "firestore_database":
		return fmt.Sprintf("%s/firestore/databases/%s/data?project=%s", consoleBase, n, p), true
	case "redis":
		if region == "" {
			return "", false
		}
		return fmt.Sprintf("%s/memorystore/redis/locations/%s/instances/%s/details?project=%s", consoleBase, url.PathEscape(region), n, p), true
	default:
		// service_account (needs a numeric unique ID we don't carry),
		// cloud_scheduler_job (console is list-only, no per-job page),
		// artifact_registry (detail URL depends on repo format, not
		// modeled), and every other type_id: no reliable per-object link.
		return "", false
	}
}

// extractProjectRegion reads the metaKeys already preserved by
// internal/app/icg/import_types.go (project/projectId/project_id,
// region/location) out of a free-form Entity.Metadata blob. Absent or
// non-string values yield "", never an error — metadata is only populated
// today via Terraform/CAI import (CD-ICG-VIEWER-GCP-CONSOLE-LINKS scope doc).
func extractProjectRegion(metadata json.RawMessage) (project, region string) {
	if len(metadata) == 0 {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(metadata, &m); err != nil {
		return "", ""
	}
	project = firstString(m, "project", "projectId", "project_id")
	region = firstString(m, "region", "location")
	return project, region
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}
