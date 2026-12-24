package depapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// RuntimeNamingSource supplies the scope's runtime naming convention. A lookup
// failure is an error: a silent fallback would hide it as "not found".
type RuntimeNamingSource interface {
	Naming(ctx context.Context) (deploy.RuntimeNaming, error)
}

// ReverseEngineerService audits the live deploy config of each env manifest,
// read under its RUNTIME name. Read-only: never mutates infra or manifests.
type ReverseEngineerService struct {
	manifests deploy.ManifestRepo
	reader    deploy.LiveConfigReader
	sink      deploy.GraphMetadataSink // optional (EP-115 W1b); nil disables reconcile
	naming    RuntimeNamingSource      // optional; nil = manifest runtime_name or service only
}

// NewReverseEngineerService wires the service with the manifest repo and a live
// config reader (GCP impl in infra/gcp).
func NewReverseEngineerService(manifests deploy.ManifestRepo, reader deploy.LiveConfigReader) *ReverseEngineerService {
	return &ReverseEngineerService{manifests: manifests, reader: reader}
}

// SetGraphSink wires the optional CMDB sink used by ReconcileToGraph. Kept as a
// setter so the constructor signature (and its callers) stays unchanged.
func (s *ReverseEngineerService) SetGraphSink(sink deploy.GraphMetadataSink) {
	s.sink = sink
}

// SetRuntimeNaming wires the naming convention source (setter: same reason).
func (s *ReverseEngineerService) SetRuntimeNaming(src RuntimeNamingSource) {
	s.naming = src
}

// loadNaming returns the naming convention once per call. A lookup failure wraps
// ErrProviderReadFailed (422 with the reason) and never falls back to the logical name.
func (s *ReverseEngineerService) loadNaming(ctx context.Context) (deploy.RuntimeNaming, error) {
	if s.naming == nil {
		return deploy.NewRuntimeNaming("", nil), nil
	}
	n, err := s.naming.Naming(ctx)
	if err != nil {
		return deploy.RuntimeNaming{}, fmt.Errorf("depapp: runtime naming: %w: %w", deploy.ErrProviderReadFailed, err)
	}
	return n, nil
}

// runtimeNames resolves and validates every runtime name before any gcloud call.
func runtimeNames(naming deploy.RuntimeNaming, manifests []deploy.Manifest) ([]string, error) {
	names := make([]string, len(manifests))
	for i, m := range manifests {
		n, err := naming.ResolveChecked(m)
		if err != nil {
			return nil, fmt.Errorf("depapp: %w", err)
		}
		names[i] = n
	}
	return names, nil
}

// readLive reads one service under its runtime name and stamps RuntimeName and
// State. A read-error names the service, the runtime name and the gcloud message.
func (s *ReverseEngineerService) readLive(ctx context.Context, project, region string, m deploy.Manifest, runtimeName string) (deploy.LiveServiceConfig, error) {
	live, err := s.reader.ReadService(ctx, project, region, runtimeName)
	if err != nil {
		return deploy.LiveServiceConfig{}, fmt.Errorf("depapp: read live %s (runtime name %s): %w", m.Service, runtimeName, err)
	}
	live.RuntimeName = runtimeName
	live.State = live.EffectiveState()
	if live.State == deploy.LiveStateReadError {
		return deploy.LiveServiceConfig{}, fmt.Errorf("depapp: read live %s (runtime name %s): %w: reader reported state %s",
			m.Service, runtimeName, deploy.ErrProviderReadFailed, live.State)
	}
	return live, nil
}

// ReconcileToGraph merges live config into the ICG entity (LOGICAL name) for
// state read only; other states are skipped with a reason, read-error stops.
func (s *ReverseEngineerService) ReconcileToGraph(ctx context.Context, project, region string, env deploy.Env) (deploy.ReconcileGraphResult, error) {
	if project == "" || region == "" {
		return deploy.ReconcileGraphResult{}, fmt.Errorf("depapp: project and region are required")
	}
	if s.sink == nil {
		return deploy.ReconcileGraphResult{}, fmt.Errorf("depapp: graph metadata sink not configured")
	}
	manifests, err := s.manifests.ListManifests(ctx, env)
	if err != nil {
		return deploy.ReconcileGraphResult{}, fmt.Errorf("depapp: list manifests: %w", err)
	}
	naming, err := s.loadNaming(ctx)
	if err != nil {
		return deploy.ReconcileGraphResult{}, err
	}
	names, err := runtimeNames(naming, manifests)
	if err != nil {
		return deploy.ReconcileGraphResult{}, err
	}
	// Phase 1 reads every service and writes nothing: a read-error stops the
	// call before the graph changes. Phase 2 merges, in manifest order.
	lives := make([]deploy.LiveServiceConfig, len(manifests))
	for i, m := range manifests {
		live, rErr := s.readLive(ctx, project, region, m, names[i])
		if rErr != nil {
			return deploy.ReconcileGraphResult{}, rErr
		}
		lives[i] = live
	}
	result := deploy.ReconcileGraphResult{Env: string(env)}
	for i, m := range manifests {
		live := lives[i]
		if live.State != deploy.LiveStateRead {
			result.Skip(m.Service, deploy.SkipReason(live.State, live.RuntimeName))
			continue
		}
		updated, mErr := s.sink.MergeEntityMetadata(ctx, string(env), "service", m.Service, deploy.LiveConfigFields(live))
		if mErr != nil {
			return deploy.ReconcileGraphResult{}, fmt.Errorf("depapp: merge metadata %s: %w", m.Service, mErr)
		}
		if updated {
			result.Updated = append(result.Updated, m.Service)
		} else {
			result.Skip(m.Service, deploy.SkipReasonNoGraphEntity)
		}
	}
	return result, nil
}

// Audit reads each manifest's live Cloud Run config under its runtime name.
// Ok=false when any service has gaps; a read-error stops the call.
func (s *ReverseEngineerService) Audit(ctx context.Context, project, region string, env deploy.Env) (deploy.ReverseEngineerReport, error) {
	return s.audit(ctx, project, region, env, "")
}

// AuditOne audits one service, named by its LOGICAL name. An unknown name is
// deploy.ErrNotFound and no live read happens (CD-DEPLOY-AUDIT-BRIEF-SHAPE).
func (s *ReverseEngineerService) AuditOne(ctx context.Context, project, region string, env deploy.Env, service string) (deploy.ReverseEngineerReport, error) {
	if service == "" {
		return deploy.ReverseEngineerReport{}, fmt.Errorf("depapp: service is required")
	}
	return s.audit(ctx, project, region, env, service)
}

// audit reads every manifest of the env, or only the manifest named by only.
func (s *ReverseEngineerService) audit(ctx context.Context, project, region string, env deploy.Env, only string) (deploy.ReverseEngineerReport, error) {
	if project == "" || region == "" {
		return deploy.ReverseEngineerReport{}, fmt.Errorf("depapp: project and region are required")
	}
	manifests, err := s.manifests.ListManifests(ctx, env)
	if err != nil {
		return deploy.ReverseEngineerReport{}, fmt.Errorf("depapp: list manifests: %w", err)
	}
	if only != "" {
		if manifests = onlyService(manifests, only); len(manifests) == 0 {
			return deploy.ReverseEngineerReport{}, fmt.Errorf("depapp: service %q is not in the manifests of env %s: %w", only, env, deploy.ErrNotFound)
		}
	}
	naming, err := s.loadNaming(ctx)
	if err != nil {
		return deploy.ReverseEngineerReport{}, err
	}
	names, err := runtimeNames(naming, manifests)
	if err != nil {
		return deploy.ReverseEngineerReport{}, err
	}
	report := deploy.ReverseEngineerReport{
		Env:      string(env),
		Provider: s.reader.Provider(),
		Project:  project,
		Region:   region,
		Ok:       true,
	}
	for i, m := range manifests {
		live, rErr := s.readLive(ctx, project, region, m, names[i])
		if rErr != nil {
			return deploy.ReverseEngineerReport{}, rErr
		}
		audit := deploy.AuditService(m.Service, manifestEnvKeys(m), live).CheckAccount(m.ServiceAccounts)
		if len(audit.Gaps) > 0 {
			report.Ok = false
		}
		report.Services = append(report.Services, audit)
	}
	return report, nil
}

// onlyService returns the manifest of the named service, or nil.
func onlyService(manifests []deploy.Manifest, name string) []deploy.Manifest {
	for _, m := range manifests {
		if m.Service == name {
			return []deploy.Manifest{m}
		}
	}
	return nil
}

func manifestEnvKeys(m deploy.Manifest) []string {
	keys := make([]string, 0, len(m.EnvVars))
	for _, ev := range m.EnvVars {
		if ev.Key != "" {
			keys = append(keys, ev.Key)
		}
	}
	return keys
}
