package icgapp

import "context"

// MockResourceLister is an in-memory CloudResourceLister for offline testing and
// credential-free dry runs (AC4). It honours the same kind/project filtering
// semantics as the real GCP lister.
type MockResourceLister struct {
	provider  string
	resources []CloudResource
}

// NewMockResourceLister wraps a fixed set of resources. An empty provider
// defaults to "mock".
func NewMockResourceLister(provider string, resources []CloudResource) *MockResourceLister {
	if provider == "" {
		provider = "mock"
	}
	return &MockResourceLister{provider: provider, resources: resources}
}

func (m *MockResourceLister) Provider() string { return m.provider }

// ListResources returns fixture resources filtered by kind (all supported when
// empty) and by project when both the filter and the resource carry one.
func (m *MockResourceLister) ListResources(_ context.Context, project string, kinds []string) ([]CloudResource, error) {
	want := make(map[string]bool)
	for _, k := range resolveKinds(kinds, gcpSupportedKinds) {
		want[k] = true
	}
	var out []CloudResource
	for _, r := range m.resources {
		if !want[r.Kind] {
			continue
		}
		if project != "" && r.Project != "" && r.Project != project {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
