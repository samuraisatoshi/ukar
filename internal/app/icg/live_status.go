package icgapp

import "context"

// LiveStatusReader reads a single resource's live config from its cloud
// provider — the ICG counterpart to CloudResourceLister (which only lists
// identity/labels): this returns the rich per-resource fields a NOC/Infra/
// Security team needs to act (CD-ICG-LIVE-STATUS-COLLECT). found=false means
// the resource doesn't exist (a finding, not an error) — mirrors
// gcp.GcpLiveConfigReader.ReadService's Found:false convention in the deploy
// bounded context.
type LiveStatusReader interface {
	ReadLiveStatus(ctx context.Context, project, region, name string) (fields map[string]any, found bool, err error)
}

