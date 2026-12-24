package depapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// ManifestPorts bundles the manifest-related ports ManifestService depends on.
// Grouping fine-grained ISP interfaces keeps the constructor signature small
type ManifestPorts struct {
	Manifests deploy.ManifestRepo
	// Archive, Graph and Changes are the ports of the retire (CD-DEPLOY-MANIFEST-RETIRE).
	// A nil port makes a real retire fail with ErrRetireNotConfigured before any write.
	Archive ManifestArchive
	Graph   ServiceEntityGraph
	Changes ManifestChangeLog
}

// ManifestService implements manifest lifecycle use cases: validate, audit,
// persist, and mutate deployment manifests. It orchestrates the deploy domain
// through the injected ports only — no infrastructure is imported.
type ManifestService struct {
	ports ManifestPorts
	clock deploy.Clock
}

// NewManifestService wires a ManifestService with its ports and clock.
func NewManifestService(ports ManifestPorts, clock deploy.Clock) *ManifestService {
	return &ManifestService{ports: ports, clock: clock}
}

// Save validates m and persists it via the repo. If Manifest.Validate returns
// any problems the returned error wraps ErrManifestInvalid with the aggregated
// messages. The sentinel is detectable with errors.Is.
func (s *ManifestService) Save(ctx context.Context, m deploy.Manifest) error {
	if problems := m.Validate(); len(problems) > 0 {
		return fmt.Errorf("depapp: manifest %q env %q: %w: %s",
			m.Service, string(m.Env), ErrManifestInvalid, strings.Join(problems, "; "))
	}
	return s.ports.Manifests.SaveManifest(ctx, m)
}

// Get returns the manifest for the given service+env pair, or deploy.ErrNotFound
// when absent.
func (s *ManifestService) Get(ctx context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	return s.ports.Manifests.GetManifest(ctx, service, env)
}

// List returns all manifests for the given environment. An empty env returns
// manifests for all environments.
func (s *ManifestService) List(ctx context.Context, env deploy.Env) ([]deploy.Manifest, error) {
	return s.ports.Manifests.ListManifests(ctx, env)
}

// Validate loads the manifest for service+env and runs domain structural
// validation. Returns the list of problem descriptions (empty slice = valid).
func (s *ManifestService) Validate(ctx context.Context, service string, env deploy.Env) ([]string, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return nil, err
	}
	return m.Validate(), nil
}

// Audit returns security findings for the manifest identified by service+env.
// Findings NEVER contain plaintext secret values — all secret values are masked
// as *** in the returned strings.
func (s *ManifestService) Audit(ctx context.Context, service string, env deploy.Env) ([]string, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return nil, err
	}
	return auditManifest(m), nil
}

// broadIAMRoles lists IAM roles considered too permissive in any environment.
var broadIAMRoles = map[string]bool{
	"roles/owner":  true,
	"roles/editor": true,
}

// auditManifest applies security heuristics to m and returns findings. Secret
// values are ALWAYS masked (***) — never emitted in plaintext.
func auditManifest(m deploy.Manifest) []string {
	var findings []string

	// Secret env var with non-empty plaintext value stored in the manifest.
	for _, ev := range m.EnvVars {
		if ev.Secret && ev.Value != "" {
			// Value is intentionally NOT included — always masked.
			findings = append(findings,
				fmt.Sprintf("env var %q is marked secret but carries a plaintext value (***); "+
					"store it in a secret manager instead", ev.Key))
		}
	}

	// Overly broad IAM roles.
	for _, b := range m.IAM {
		if broadIAMRoles[b.Role] {
			findings = append(findings,
				fmt.Sprintf("IAM binding member=%q has overly broad role %q; apply least-privilege",
					b.Member, b.Role))
		}
	}

	// Production environment without VPC configuration.
	if m.Env == deploy.EnvProd && m.Network.VPC == "" {
		findings = append(findings,
			"production manifest has no VPC configured; set network.vpc to restrict egress")
	}

	return findings
}

// ---------------------------------------------------------------------------
// Mutations — each loads the existing manifest, applies the requested change,
// rebuilds via deploy.NewManifest (which makes defensive copies and validates
// service+env), runs Manifest.Validate for structural checks, and persists the
// result. Returned manifest is the newly persisted copy.
// ---------------------------------------------------------------------------

// rebuild constructs a new Manifest from m's current fields, then runs
// structural validation. Returns a wrapped ErrManifestInvalid on failure.
func rebuild(m deploy.Manifest) (deploy.Manifest, error) {
	next, err := deploy.NewManifest(
		m.Service, m.Env, m.Image,
		m.Services, m.EnvVars, m.Flags, m.IAM,
		m.ServiceAccounts, m.Subscriptions,
		m.Network, m.Workload, m.UseGroups,
	)
	if err != nil {
		return deploy.Manifest{}, err
	}
	// NewManifest does not carry these fields; preserve them across mutations so a
	// mutation never silently drops the workload type, the EP-117 ownership markers,
	// or the ParamRef dependencies declared on the manifest.
	next.WorkloadType = m.WorkloadType
	next.Ownership = m.Ownership
	next.Params = m.Params
	if problems := next.Validate(); len(problems) > 0 {
		return deploy.Manifest{}, fmt.Errorf("depapp: manifest %q env %q: %w: %s",
			m.Service, string(m.Env), ErrManifestInvalid, strings.Join(problems, "; "))
	}
	return next, nil
}

// saveRebuilt rebuilds m and persists it if valid. Returns the persisted copy.
func (s *ManifestService) saveRebuilt(ctx context.Context, m deploy.Manifest) (deploy.Manifest, error) {
	next, err := rebuild(m)
	if err != nil {
		return deploy.Manifest{}, err
	}
	if err := s.ports.Manifests.SaveManifest(ctx, next); err != nil {
		return deploy.Manifest{}, err
	}
	return next, nil
}

// AddEnvVar appends ev to the manifest and persists the validated copy.
func (s *ManifestService) AddEnvVar(ctx context.Context, service string, env deploy.Env, ev deploy.EnvVar) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.EnvVars = append(m.EnvVars, ev)
	return s.saveRebuilt(ctx, m)
}

// AddEnvVars appends every env var in evs to the manifest in a single
// load/save cycle and persists the validated copy. Adding N vars this way is
// atomic (one GetManifest + one saveRebuilt): either all are persisted or, on a
// save/validation failure, none are. Input validation (non-empty keys, no
// duplicates) is the caller's responsibility at the HTTP boundary.
func (s *ManifestService) AddEnvVars(ctx context.Context, service string, env deploy.Env, evs []deploy.EnvVar) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.EnvVars = append(m.EnvVars, evs...)
	return s.saveRebuilt(ctx, m)
}

// RemoveEnvVar removes the env var with the given key and persists the result.
func (s *ManifestService) RemoveEnvVar(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	filtered := make([]deploy.EnvVar, 0, len(m.EnvVars))
	for _, ev := range m.EnvVars {
		if ev.Key != key {
			filtered = append(filtered, ev)
		}
	}
	m.EnvVars = filtered
	return s.saveRebuilt(ctx, m)
}

// AddFlag appends f to the manifest's flag list and persists.
func (s *ManifestService) AddFlag(ctx context.Context, service string, env deploy.Env, f deploy.Flag) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Flags = append(m.Flags, f)
	return s.saveRebuilt(ctx, m)
}

// RemoveFlag removes the flag with the given name and persists.
func (s *ManifestService) RemoveFlag(ctx context.Context, service string, env deploy.Env, name string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	filtered := make([]deploy.Flag, 0, len(m.Flags))
	for _, fl := range m.Flags {
		if fl.Name != name {
			filtered = append(filtered, fl)
		}
	}
	m.Flags = filtered
	return s.saveRebuilt(ctx, m)
}

// AddService appends svc to the manifest's service list and persists.
func (s *ManifestService) AddService(ctx context.Context, service string, env deploy.Env, svc deploy.ServiceSpec) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Services = append(m.Services, svc)
	return s.saveRebuilt(ctx, m)
}

// AddServiceAccount appends sa to the manifest's service accounts and persists.
func (s *ManifestService) AddServiceAccount(ctx context.Context, service string, env deploy.Env, sa string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.ServiceAccounts = append(m.ServiceAccounts, sa)
	return s.saveRebuilt(ctx, m)
}

// AddIAM appends b to the manifest's IAM bindings and persists.
func (s *ManifestService) AddIAM(ctx context.Context, service string, env deploy.Env, b deploy.IAMBinding) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.IAM = append(m.IAM, b)
	return s.saveRebuilt(ctx, m)
}

// SetNetwork replaces the manifest's network configuration and persists.
func (s *ManifestService) SetNetwork(ctx context.Context, service string, env deploy.Env, net deploy.NetworkSpec) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Network = net
	return s.saveRebuilt(ctx, m)
}

// AddSubscription appends sub to the manifest's subscription list and persists.
func (s *ManifestService) AddSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Subscriptions = append(m.Subscriptions, sub)
	return s.saveRebuilt(ctx, m)
}

// RemoveSubscription removes the subscription with the given name and persists.
func (s *ManifestService) RemoveSubscription(ctx context.Context, service string, env deploy.Env, sub string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	filtered := make([]string, 0, len(m.Subscriptions))
	for _, s2 := range m.Subscriptions {
		if s2 != sub {
			filtered = append(filtered, s2)
		}
	}
	m.Subscriptions = filtered
	return s.saveRebuilt(ctx, m)
}

// AddParam appends p to the manifest's Params (ParamRef) list and persists.
func (s *ManifestService) AddParam(ctx context.Context, service string, env deploy.Env, p deploy.ParamRef) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Params = append(m.Params, p)
	return s.saveRebuilt(ctx, m)
}

// RemoveParam removes the ParamRef with the given key and persists the result.
func (s *ManifestService) RemoveParam(ctx context.Context, service string, env deploy.Env, key string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	filtered := make([]deploy.ParamRef, 0, len(m.Params))
	for _, p := range m.Params {
		if p.Key != key {
			filtered = append(filtered, p)
		}
	}
	m.Params = filtered
	return s.saveRebuilt(ctx, m)
}

// SetWorkload replaces the manifest's workload spec and persists.
func (s *ManifestService) SetWorkload(ctx context.Context, service string, env deploy.Env, w deploy.WorkloadSpec) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Workload = w
	return s.saveRebuilt(ctx, m)
}

// SetUseGroups sets the UseGroups flag and persists.
func (s *ManifestService) SetUseGroups(ctx context.Context, service string, env deploy.Env, useGroups bool) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.UseGroups = useGroups
	return s.saveRebuilt(ctx, m)
}

// GroupShow returns the ServiceSpec with the given name (case-insensitive) from
// the manifest identified by service+env. Returns deploy.ErrNotFound when absent.
func (s *ManifestService) GroupShow(ctx context.Context, service string, env deploy.Env, name string) (deploy.ServiceSpec, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.ServiceSpec{}, err
	}
	for _, svc := range m.Services {
		if strings.EqualFold(svc.Name, name) {
			return svc, nil
		}
	}
	return deploy.ServiceSpec{}, fmt.Errorf("depapp: service group %q: %w", name, deploy.ErrNotFound)
}

// CopyToEnv copies the manifest from sourceEnv to targetEnv by persisting it
// under the target environment key. Returns the newly persisted manifest.
func (s *ManifestService) CopyToEnv(ctx context.Context, service string, sourceEnv, targetEnv deploy.Env) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, sourceEnv)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Env = targetEnv
	return s.saveRebuilt(ctx, m)
}

// SetOwnership replaces the EP-117 ownership markers (owner, consumers,
// platform_owned) on the manifest identified by service+env and persists it.
// Authorization (only the current owner may change ownership) is enforced by the
// HTTP-layer authz decorator before this is called.
func (s *ManifestService) SetOwnership(ctx context.Context, service string, env deploy.Env, own shared.Ownership) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	m.Ownership = own
	return s.saveRebuilt(ctx, m)
}

// SetWriteDelegation grants or revokes delegated write access for
// delegateWorkspaceID (Decision D, 2026-08-29). This method itself performs NO
// authorization — the by_human=true gate lives entirely in
// handleManifestSetWriteDelegation, and the authz decorator deliberately does
// not re-check ownership before calling this (see authzManifestSvc in
// internal/infra/httpapi/deploy). Never call this from anywhere else.
// grantedBy and justification are recorded in the DelegationAudit trail
// (post-review fix, 2026-08-29) alongside the DelegatedWriters membership
// change, so a grant is always traceable to who authorized it and why.
func (s *ManifestService) SetWriteDelegation(ctx context.Context, service string, env deploy.Env, delegateWorkspaceID string, grant bool, grantedBy, justification string) (deploy.Manifest, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return deploy.Manifest{}, err
	}
	now := s.clock.Now()
	if grant {
		m.Ownership = m.Ownership.WithDelegatedWriter(delegateWorkspaceID).
			WithDelegationRecord(delegateWorkspaceID, grantedBy, justification, now)
	} else {
		m.Ownership = m.Ownership.WithoutDelegatedWriter(delegateWorkspaceID).
			WithDelegationRevokeRecord(delegateWorkspaceID, now)
	}
	return s.saveRebuilt(ctx, m)
}

// InfraVerify runs Validate and Audit for service+env and returns their results
// as separate slices. Either slice is nil when the corresponding check passes.
func (s *ManifestService) InfraVerify(ctx context.Context, service string, env deploy.Env) ([]string, []string, error) {
	vProblems, err := s.Validate(ctx, service, env)
	if err != nil {
		return nil, nil, err
	}
	aFindings, err := s.Audit(ctx, service, env)
	if err != nil {
		return nil, nil, err
	}
	return vProblems, aFindings, nil
}
