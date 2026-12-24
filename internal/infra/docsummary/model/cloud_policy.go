package model

import (
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// cloudSuffix marks an Ollama model that runs in the cloud.
const cloudSuffix = "-cloud"

// CloudSuffixPolicy implements ds.EgressPolicy. A local model passes. A name that ends with -cloud needs allowCloud.
type CloudSuffixPolicy struct {
	allowCloud bool
}

var _ ds.EgressPolicy = (*CloudSuffixPolicy)(nil)

// NewCloudSuffixPolicy builds the policy. Pass false to refuse every cloud model.
func NewCloudSuffixPolicy(allowCloud bool) *CloudSuffixPolicy {
	return &CloudSuffixPolicy{allowCloud: allowCloud}
}

// Allow returns nil for a local model. A refused cloud model wraps ds.ErrEgressDenied and names the model.
func (p *CloudSuffixPolicy) Allow(model string) error {
	if !isCloud(model) || (p != nil && p.allowCloud) {
		return nil
	}
	return fmt.Errorf("%w: model %q runs in the cloud and the policy refuses it", ds.ErrEgressDenied, model)
}

// isCloud ignores case and edge spaces, so that a changed spelling cannot skip the check.
func isCloud(model string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(model)), cloudSuffix)
}
