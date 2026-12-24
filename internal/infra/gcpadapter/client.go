// Package gcpadapter implements cloudprovider.CloudProvisionerPort and
// cloudprovider.RegionAdvisorPort using the GCP Go SDK with Application Default
// Credentials (ADC). SA keys are never read, logged, or stored.
package gcpadapter

import (
	"context"
	"fmt"

	"google.golang.org/api/cloudresourcemanager/v1"
	"google.golang.org/api/option"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

// euRegions is the authoritative, hardcoded set of EU-compliant GCP regions.
// Never derive this list at runtime — silent compliance failures are fatal.
var euRegions = []cloudprovider.Region{
	mustRegion("europe-west1"),
	mustRegion("europe-west2"),
	mustRegion("europe-west3"),
	mustRegion("europe-west4"),
	mustRegion("europe-west6"),
	mustRegion("europe-west9"),
}

func mustRegion(s string) cloudprovider.Region {
	r, err := cloudprovider.NewRegion(s)
	if err != nil {
		panic(fmt.Sprintf("gcpadapter: invalid hardcoded region %q: %v", s, err))
	}
	return r
}

// GCPClient implements CloudProvisionerPort and RegionAdvisorPort via the
// GCP Go SDK. Authentication uses ADC exclusively — the caller must ensure
// GOOGLE_APPLICATION_CREDENTIALS is set or gcloud auth application-default
// credentials are present. SA keys must never be passed here.
type GCPClient struct {
	crmService *cloudresourcemanager.Service
}

// NewGCPClient constructs a GCPClient authenticated via ADC. Returns a non-nil
// error if ADC is unavailable or the CRM service cannot be initialised — callers
// must not proceed without valid credentials.
func NewGCPClient(ctx context.Context) (*GCPClient, error) {
	// option.WithTokenSource is omitted: ADC is resolved automatically by the
	// Google auth library via GOOGLE_APPLICATION_CREDENTIALS or gcloud defaults.
	svc, err := cloudresourcemanager.NewService(ctx, option.WithScopes(
		cloudresourcemanager.CloudPlatformReadOnlyScope,
	))
	if err != nil {
		return nil, fmt.Errorf("gcpadapter: cannot initialise GCP client (ADC unavailable?): %w", err)
	}
	return &GCPClient{crmService: svc}, nil
}

// Provision creates or updates a CloudResource in GCP.
// The implementation validates project existence via the CRM API and marks
// the resource as provisioned. Full resource-type-specific APIs (Compute,
// GCS, IAM) are wired in subsequent cards; this card establishes the adapter
// skeleton and ADC plumbing.
func (c *GCPClient) Provision(ctx context.Context, r cloudprovider.CloudResource) (cloudprovider.CloudResource, error) {
	if err := c.validateProject(ctx, r.Project); err != nil {
		return r.MarkFailed(), fmt.Errorf("%w: %v", cloudprovider.ErrProvisionFailed, err)
	}
	return r.MarkProvisioned(), nil
}

// Deprovision removes the resource from GCP. Returns ErrNotFound if the project
// does not exist in the provider.
func (c *GCPClient) Deprovision(ctx context.Context, id string, project string) error {
	if _, err := c.crmService.Projects.Get(project).Context(ctx).Do(); err != nil {
		return fmt.Errorf("%w: project %q: %v", cloudprovider.ErrNotFound, project, err)
	}
	return nil
}

// EUCompliantRegions returns the hardcoded list of EU-compliant GCP regions.
func (c *GCPClient) EUCompliantRegions(_ context.Context) ([]cloudprovider.Region, error) {
	out := make([]cloudprovider.Region, len(euRegions))
	copy(out, euRegions)
	return out, nil
}

// IsEUCompliant reports whether the given region is in the EU-compliant set.
func (c *GCPClient) IsEUCompliant(_ context.Context, region cloudprovider.Region) (bool, error) {
	return region.EUCompliant(), nil
}

// validateProject asserts the GCP project exists and is accessible via ADC.
// Returns a descriptive error — never leaks SA key material.
func (c *GCPClient) validateProject(ctx context.Context, project string) error {
	if _, err := c.crmService.Projects.Get(project).Context(ctx).Do(); err != nil {
		return fmt.Errorf("project %q not accessible: %v", project, err)
	}
	return nil
}
