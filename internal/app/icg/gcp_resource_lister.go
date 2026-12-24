package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// gcloudCmd runs a gcloud invocation and returns its combined output. Injectable
// so tests can drive the lister offline without a real gcloud binary.
type gcloudCmd func(ctx context.Context, args ...string) (string, error)

func defaultGcloud(ctx context.Context, args ...string) (string, error) {
	return runCmd(ctx, ".", "gcloud", args...)
}

// GcpResourceLister lists live GCP resources per kind via the read-only gcloud
// CLI (`--format=json`). Satisfies CloudResourceLister.
type GcpResourceLister struct {
	run gcloudCmd
}

// NewGcpResourceLister builds a lister backed by the system gcloud binary.
func NewGcpResourceLister() *GcpResourceLister {
	return &GcpResourceLister{run: defaultGcloud}
}

func (l *GcpResourceLister) Provider() string { return "gcp" }

// gcpKindSpec declares how to fetch one kind and which raw keys carry its name.
type gcpKindSpec struct {
	args     func(project string) []string
	nameKeys []string
}

func gcpKindSpecs() map[string]gcpKindSpec {
	return map[string]gcpKindSpec{
		KindService: {
			args: func(p string) []string {
				return []string{"run", "services", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindCloudFunction: {
			args: func(p string) []string {
				return []string{"functions", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindWorkflow: {
			args: func(p string) []string {
				return []string{"workflows", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindPubSubSubscription: {
			args: func(p string) []string {
				return []string{"pubsub", "subscriptions", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindCloudSchedulerJob: {
			args: func(p string) []string {
				return []string{"scheduler", "jobs", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindCloudTasksQueue: {
			args: func(p string) []string {
				return []string{"tasks", "queues", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindFirewallRule: {
			args: func(p string) []string {
				return []string{"compute", "firewall-rules", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindLoadBalancer: {
			args: func(p string) []string {
				return []string{"compute", "url-maps", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindBackendService: {
			args: func(p string) []string {
				return []string{"compute", "backend-services", "list", "--project", p, "--global", "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindWAFPolicy: {
			args: func(p string) []string {
				return []string{"compute", "security-policies", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindSecret: {
			args: func(p string) []string {
				return []string{"secrets", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		// Parameter Manager: um por project, compartilhado por todos os
		// serviços. Sem ele na descoberta, todo config_param derivado de
		// manifest ficaria para sempre "declarado mas não observado" e o
		// shared-resource-missing acusaria parâmetro que existe.
		// --location=global é a convenção do workspace (params são globais).
		KindConfigParam: {
			args: func(p string) []string {
				return []string{"parametermanager", "parameters", "list", "--project", p,
					"--location=global", "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindBucket: {
			args: func(p string) []string {
				return []string{"storage", "buckets", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindServiceAccount: {
			args: func(p string) []string {
				return []string{"iam", "service-accounts", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"email", "name"},
		},
		KindPubSubTopic: {
			args: func(p string) []string {
				return []string{"pubsub", "topics", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindAPIService: {
			args: func(p string) []string {
				return []string{"services", "list", "--enabled", "--project", p, "--format=json", "--quiet"}
			},
			// name is "projects/<n>/services/<api>"; normalizeName reduces it to "<api>".
			nameKeys: []string{"name"},
		},
		KindCloudBuildTrigger: {
			args: func(p string) []string {
				return []string{"builds", "triggers", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindLogSink: {
			args: func(p string) []string {
				return []string{"logging", "sinks", "list", "--project", p, "--format=json", "--quiet"}
			},
			nameKeys: []string{"name"},
		},
		KindFirestoreDatabase: {
			args: func(p string) []string {
				return []string{"firestore", "databases", "list", "--project", p, "--format=json", "--quiet"}
			},
			// name is "projects/<p>/databases/<db>"; normalizeName reduces to "<db>".
			nameKeys: []string{"name"},
		},
	}
}

// ListResources enumerates the requested kinds (all supported when empty) for a
// project. Requires gcloud ADC; returns ErrNoGCPCredentials when unauthenticated.
func (l *GcpResourceLister) ListResources(ctx context.Context, project string, kinds []string) ([]CloudResource, error) {
	if project == "" {
		return nil, fmt.Errorf("icg.discover: project is required")
	}
	run := l.run
	if run == nil {
		run = defaultGcloud
	}

	credCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, credErr := run(credCtx, "auth", "print-access-token")
	cancel()
	if credErr != nil {
		return nil, ErrNoGCPCredentials
	}

	specs := gcpKindSpecs()
	var out []CloudResource
	for _, kind := range resolveKinds(kinds, gcpSupportedKinds) {
		spec, ok := specs[kind]
		if !ok {
			continue
		}
		kctx, kcancel := context.WithTimeout(ctx, 30*time.Second)
		raw, err := run(kctx, spec.args(project)...)
		kcancel()
		if err != nil {
			return nil, fmt.Errorf("icg.discover: list %s: %w", kind, err)
		}
		var items []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, fmt.Errorf("icg.discover: parse %s: %w", kind, err)
		}
		for _, it := range items {
			out = append(out, normalizeGCPResource(kind, project, spec, it))
		}
	}
	return out, nil
}

// normalizeGCPResource projects a raw gcloud item into a CloudResource. Name is
// taken from the kind's identity keys and reduced to its last path segment; id
// prefers a self-link/unique id and falls back to the name.
func normalizeGCPResource(kind, project string, spec gcpKindSpec, raw map[string]json.RawMessage) CloudResource {
	var name string
	for _, k := range spec.nameKeys {
		if v := strAttr(raw, k); v != "" {
			name = normalizeName(v)
			break
		}
	}
	id := firstStr(raw, "selfLink", "id", "uniqueId")
	if id == "" {
		id = name
	}
	return CloudResource{
		Kind:    kind,
		ID:      id,
		Name:    name,
		Region:  firstStr(raw, "region", "location"),
		Project: project,
		Labels:  gcpLabels(raw),
	}
}

func firstStr(raw map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		if v := strAttr(raw, k); v != "" {
			return v
		}
	}
	return ""
}

func gcpLabels(raw map[string]json.RawMessage) map[string]string {
	v, ok := raw["labels"]
	if !ok {
		return nil
	}
	var m map[string]string
	if json.Unmarshal(v, &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}
