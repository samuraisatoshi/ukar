package gcpadapter

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/api/cloudresourcemanager/v1"
	compute "google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
	storage "google.golang.org/api/storage/v1"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

// defaultMachineType is the compute instance shape used when provisioning a
// compute resource — the aggregate carries no machine spec, so a small, cheap,
// predictable default is applied and surfaced in the resource rationale.
const defaultMachineType = "e2-micro"

// defaultBootImage is the boot image family for provisioned compute instances.
const defaultBootImage = "projects/debian-cloud/global/images/family/debian-12"

// GCPProvisioningAdapter implements cloudprovider.ProvisioningService against
// the GCP Go SDK. Authentication is ADC-only (cloud-platform scope); no
// service-account key material is ever accepted, stored, or logged (OWASP A02).
type GCPProvisioningAdapter struct {
	compute *compute.Service
	storage *storage.Service
	crm     *cloudresourcemanager.Service
}

// NewGCPProvisioningAdapter constructs the adapter with the three GCP service
// clients it needs. Returns a non-nil error if ADC is unavailable or any client
// cannot be initialised — callers must not proceed without valid credentials.
func NewGCPProvisioningAdapter(ctx context.Context) (*GCPProvisioningAdapter, error) {
	computeSvc, err := compute.NewService(ctx, option.WithScopes(compute.CloudPlatformScope))
	if err != nil {
		return nil, fmt.Errorf("gcpadapter: compute client init failed (ADC unavailable?): %w", err)
	}
	storageSvc, err := storage.NewService(ctx, option.WithScopes(storage.CloudPlatformScope))
	if err != nil {
		return nil, fmt.Errorf("gcpadapter: storage client init failed (ADC unavailable?): %w", err)
	}
	crmSvc, err := cloudresourcemanager.NewService(ctx, option.WithScopes(cloudresourcemanager.CloudPlatformScope))
	if err != nil {
		return nil, fmt.Errorf("gcpadapter: crm client init failed (ADC unavailable?): %w", err)
	}
	return &GCPProvisioningAdapter{compute: computeSvc, storage: storageSvc, crm: crmSvc}, nil
}

// Create provisions the resource in GCP, dispatching by resource type.
func (a *GCPProvisioningAdapter) Create(ctx context.Context, r cloudprovider.CloudResource) (cloudprovider.CloudResource, error) {
	var err error
	switch r.Type {
	case cloudprovider.ResourceTypeStorage:
		err = a.createBucket(ctx, r)
	case cloudprovider.ResourceTypeNetworking:
		err = a.createNetwork(ctx, r)
	case cloudprovider.ResourceTypeCompute:
		err = a.createInstance(ctx, r)
	case cloudprovider.ResourceTypeIAM:
		// An IAM "resource" is materialised by binding its declared roles.
		for _, b := range r.IAMBindings {
			if err = a.bindProjectIAM(ctx, r.Project, b.Member, b.Role); err != nil {
				break
			}
		}
	default:
		return r.MarkFailed(), fmt.Errorf("%w: unsupported resource type %q",
			cloudprovider.ErrProvisionFailed, r.Type)
	}
	if err != nil {
		return r.MarkFailed(), fmt.Errorf("%w: %s", cloudprovider.ErrProvisionFailed, maskSecrets(err.Error()))
	}
	return r.MarkProvisioned(), nil
}

func (a *GCPProvisioningAdapter) createBucket(ctx context.Context, r cloudprovider.CloudResource) error {
	bucket := &storage.Bucket{Name: r.ID, Location: strings.ToUpper(r.Region.String())}
	_, err := a.storage.Buckets.Insert(r.Project, bucket).Context(ctx).Do()
	return err
}

func (a *GCPProvisioningAdapter) createNetwork(ctx context.Context, r cloudprovider.CloudResource) error {
	network := &compute.Network{Name: r.ID, AutoCreateSubnetworks: true}
	_, err := a.compute.Networks.Insert(r.Project, network).Context(ctx).Do()
	return err
}

func (a *GCPProvisioningAdapter) createInstance(ctx context.Context, r cloudprovider.CloudResource) error {
	zone := zoneFromRegion(r.Region.String())
	instance := &compute.Instance{
		Name:        r.ID,
		MachineType: fmt.Sprintf("zones/%s/machineTypes/%s", zone, defaultMachineType),
		Disks: []*compute.AttachedDisk{{
			Boot:             true,
			AutoDelete:       true,
			InitializeParams: &compute.AttachedDiskInitializeParams{SourceImage: defaultBootImage},
		}},
		NetworkInterfaces: []*compute.NetworkInterface{{Network: "global/networks/default"}},
	}
	_, err := a.compute.Instances.Insert(r.Project, zone, instance).Context(ctx).Do()
	return err
}

// List returns matching resources from GCP. An empty filter.Type lists every
// supported type; a status filter other than provisioned yields nothing since
// every live provider resource is, by definition, provisioned.
func (a *GCPProvisioningAdapter) List(ctx context.Context, filter cloudprovider.ProvisioningFilter) ([]cloudprovider.CloudResource, error) {
	if filter.Project == "" {
		return nil, cloudprovider.ErrEmptyProject
	}
	if filter.Status != "" && filter.Status != cloudprovider.ResourceStatusProvisioned {
		return nil, nil
	}

	var out []cloudprovider.CloudResource
	want := func(t cloudprovider.ResourceType) bool { return filter.Type == "" || filter.Type == t }

	if want(cloudprovider.ResourceTypeStorage) {
		rs, err := a.listBuckets(ctx, filter.Project)
		if err != nil {
			return nil, fmt.Errorf("list storage: %s", maskSecrets(err.Error()))
		}
		out = append(out, rs...)
	}
	if want(cloudprovider.ResourceTypeNetworking) {
		rs, err := a.listNetworks(ctx, filter.Project)
		if err != nil {
			return nil, fmt.Errorf("list networking: %s", maskSecrets(err.Error()))
		}
		out = append(out, rs...)
	}
	if want(cloudprovider.ResourceTypeCompute) {
		rs, err := a.listInstances(ctx, filter.Project)
		if err != nil {
			return nil, fmt.Errorf("list compute: %s", maskSecrets(err.Error()))
		}
		out = append(out, rs...)
	}
	return out, nil
}

func (a *GCPProvisioningAdapter) listBuckets(ctx context.Context, project string) ([]cloudprovider.CloudResource, error) {
	resp, err := a.storage.Buckets.List(project).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	out := make([]cloudprovider.CloudResource, 0, len(resp.Items))
	for _, b := range resp.Items {
		out = append(out, reconstitute(b.Name, cloudprovider.ResourceTypeStorage, strings.ToLower(b.Location), project))
	}
	return out, nil
}

func (a *GCPProvisioningAdapter) listNetworks(ctx context.Context, project string) ([]cloudprovider.CloudResource, error) {
	resp, err := a.compute.Networks.List(project).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	out := make([]cloudprovider.CloudResource, 0, len(resp.Items))
	for _, n := range resp.Items {
		// Networks are a global resource; "global" is a non-empty placeholder region.
		out = append(out, reconstitute(n.Name, cloudprovider.ResourceTypeNetworking, "global", project))
	}
	return out, nil
}

func (a *GCPProvisioningAdapter) listInstances(ctx context.Context, project string) ([]cloudprovider.CloudResource, error) {
	resp, err := a.compute.Instances.AggregatedList(project).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	var out []cloudprovider.CloudResource
	for _, scoped := range resp.Items {
		for _, inst := range scoped.Instances {
			out = append(out, reconstitute(inst.Name, cloudprovider.ResourceTypeCompute, regionFromZoneURL(inst.Zone), project))
		}
	}
	return out, nil
}

// Delete removes the referenced resource from GCP, dispatching by type.
func (a *GCPProvisioningAdapter) Delete(ctx context.Context, ref cloudprovider.ResourceRef) error {
	if err := ref.Validate(); err != nil {
		return err
	}
	var err error
	switch ref.Type {
	case cloudprovider.ResourceTypeStorage:
		err = a.storage.Buckets.Delete(ref.ID).Context(ctx).Do()
	case cloudprovider.ResourceTypeNetworking:
		_, err = a.compute.Networks.Delete(ref.Project, ref.ID).Context(ctx).Do()
	case cloudprovider.ResourceTypeCompute:
		_, err = a.compute.Instances.Delete(ref.Project, zoneFromRegion(ref.Region.String()), ref.ID).Context(ctx).Do()
	default:
		return fmt.Errorf("%w: cannot delete resource type %q", cloudprovider.ErrInvalidResourceType, ref.Type)
	}
	if err != nil {
		if isNotFound(err) {
			return fmt.Errorf("%w: %s %q", cloudprovider.ErrNotFound, ref.Type, ref.ID)
		}
		return fmt.Errorf("delete %s %q: %s", ref.Type, ref.ID, maskSecrets(err.Error()))
	}
	return nil
}

// BindIAM appends a (member, role) binding to the resource's project IAM policy.
func (a *GCPProvisioningAdapter) BindIAM(ctx context.Context, r cloudprovider.CloudResource, member, role string) (cloudprovider.CloudResource, error) {
	if member == "" || role == "" {
		return r, cloudprovider.ErrInvalidBinding
	}
	if r.Project == "" {
		return r, cloudprovider.ErrEmptyProject
	}
	if err := a.bindProjectIAM(ctx, r.Project, member, role); err != nil {
		return r, fmt.Errorf("bind iam: %s", maskSecrets(err.Error()))
	}
	r.IAMBindings = append(r.IAMBindings, cloudprovider.IAMBinding{Member: member, Role: role})
	return r, nil
}

// bindProjectIAM performs the read-modify-write IAM policy update, merging the
// member into any existing binding for the role to avoid clobbering peers.
func (a *GCPProvisioningAdapter) bindProjectIAM(ctx context.Context, project, member, role string) error {
	policy, err := a.crm.Projects.GetIamPolicy(project, &cloudresourcemanager.GetIamPolicyRequest{}).Context(ctx).Do()
	if err != nil {
		return err
	}
	var bound bool
	for _, b := range policy.Bindings {
		if b.Role == role {
			if !slices.Contains(b.Members, member) {
				b.Members = append(b.Members, member)
			}
			bound = true
			break
		}
	}
	if !bound {
		policy.Bindings = append(policy.Bindings, &cloudresourcemanager.Binding{Role: role, Members: []string{member}})
	}
	_, err = a.crm.Projects.SetIamPolicy(project, &cloudresourcemanager.SetIamPolicyRequest{Policy: policy}).Context(ctx).Do()
	return err
}

// ── helpers ────────────────────────────────────────────────────────────────

// reconstitute rebuilds a provisioned CloudResource from provider data. The
// aggregate constructor is intentionally bypassed: these resources already exist
// in the provider, so this is repository-style reconstitution, not creation.
func reconstitute(id string, t cloudprovider.ResourceType, region, project string) cloudprovider.CloudResource {
	reg, _ := cloudprovider.NewRegion(fallback(region, "global"))
	return cloudprovider.CloudResource{
		ID:      id,
		Type:    t,
		Region:  reg,
		Project: project,
		Status:  cloudprovider.ResourceStatusProvisioned,
	}
}

// zoneFromRegion derives a default zone by appending "-b" to the region. GCP
// regions expose zones suffixed -a/-b/-c; -b is consistently available.
func zoneFromRegion(region string) string {
	if region == "" {
		return "europe-west3-b"
	}
	return region + "-b"
}

// regionFromZoneURL extracts the region from a fully-qualified zone URL such as
// ".../zones/europe-west3-b" → "europe-west3".
func regionFromZoneURL(zoneURL string) string {
	zone := zoneURL
	if i := strings.LastIndex(zoneURL, "/"); i >= 0 {
		zone = zoneURL[i+1:]
	}
	if i := strings.LastIndex(zone, "-"); i >= 0 {
		return zone[:i]
	}
	return fallback(zone, "global")
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func isNotFound(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "notfound") || strings.Contains(msg, "not found") ||
		strings.Contains(msg, "404") || strings.Contains(msg, "does not exist")
}

// secretRe matches anything resembling leaked credential material so it can be
// redacted before an error string crosses an API boundary or reaches a log
// (OWASP A02/A09 defence-in-depth — ADC means keys should never appear here,
// but this guarantees it even if a future SDK error embeds a token).
var secretRe = regexp.MustCompile(`(?i)(private[_-]?key|bearer\s+[a-z0-9._\-]+|ya29\.[a-z0-9._\-]+|-----BEGIN[ A-Z]+PRIVATE KEY-----[\s\S]*?-----END[ A-Z]+PRIVATE KEY-----)`)

// maskSecrets redacts credential-like substrings from a message.
func maskSecrets(msg string) string {
	return secretRe.ReplaceAllString(msg, "[REDACTED]")
}
