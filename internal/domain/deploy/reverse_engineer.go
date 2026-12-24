package deploy

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// LiveServiceConfig is the config read from a deployed Cloud Run revision.
// Found is true only for State read; State and RuntimeName are additive.
type LiveServiceConfig struct {
	Found       bool      `json:"found"`
	State       LiveState `json:"state,omitempty"`
	RuntimeName string    `json:"runtime_name,omitempty"`
	// ServiceAccount is the account of the service template. Empty after a good read: the revision names none, so it runs as the default account.
	ServiceAccount string   `json:"service_account,omitempty"`
	VPCConnector   string   `json:"vpc_connector,omitempty"`
	VPCEgress      string   `json:"vpc_egress,omitempty"`
	EnvKeys        []string `json:"env_keys,omitempty"`
	StartupProbe   bool     `json:"startup_probe"`
	LivenessProbe  bool     `json:"liveness_probe"`
	// Exposure and PublicInvoker are cloud-neutral (CD-DEPLOY-LIVE-INGRESS-AUTH). Empty means unknown, never safe.
	// They are not in LiveConfigFields or AuditService, so the old outputs do not change.
	Exposure            Exposure `json:"exposure,omitempty"`
	PublicInvoker       Tristate `json:"public_invoker,omitempty"`
	PublicInvokerReason string   `json:"public_invoker_reason,omitempty"`
}

// LiveConfigReader reads a deployed service's config by RUNTIME name. Read-only;
// a read-error is an error return (docs/oracle-guides/deploy-scan-reconcile.md).
type LiveConfigReader interface {
	ReadService(ctx context.Context, project, region, service string) (LiveServiceConfig, error)
	Provider() string
}

// GraphMetadataSink writes observed live config back into the CMDB (EP-115 W1b):
// it merges the given fields into the metadata of the ICG entity identified by
// (env, entityType, name). Merge (not replace) so unrelated metadata is
// preserved; a missing entity is a no-op skip (reconcile only annotates what is
// already declared). Implemented in the composition root over the ICG service.
type GraphMetadataSink interface {
	MergeEntityMetadata(ctx context.Context, env, entityType, name string, fields map[string]string) (updated bool, err error)
}

// ReconcileGraphResult lists merged and skipped services by LOGICAL name; every
// skipped service has a Reasons entry (docs/oracle-guides/deploy-scan-reconcile.md).
type ReconcileGraphResult struct {
	Env     string            `json:"env"`
	Updated []string          `json:"updated,omitempty"`
	Skipped []string          `json:"skipped,omitempty"`
	Reasons map[string]string `json:"reasons,omitempty"`
}

// Skip records a skipped service together with the reason.
func (r *ReconcileGraphResult) Skip(service, reason string) {
	r.Skipped = append(r.Skipped, service)
	if r.Reasons == nil {
		r.Reasons = map[string]string{}
	}
	r.Reasons[service] = reason
}

// LiveConfigFields flattens a LiveServiceConfig into the string fields written
// to entity metadata. Deterministic — same input yields the same map, so
// reconciling twice is idempotent.
func LiveConfigFields(live LiveServiceConfig) map[string]string {
	f := map[string]string{
		"observed":                 "true",
		"observed_service_account": live.ServiceAccount,
		"vpc_connector":            live.VPCConnector,
		"vpc_egress":               live.VPCEgress,
		"startup_probe":            strconv.FormatBool(live.StartupProbe),
		"liveness_probe":           strconv.FormatBool(live.LivenessProbe),
	}
	if len(live.EnvKeys) > 0 {
		keys := append([]string(nil), live.EnvKeys...)
		sort.Strings(keys)
		f["live_env_keys"] = strings.Join(keys, ",")
	}
	return f
}

// ServiceAudit is the reverse-engineering result for one service: the live
// config, the manifest-declared env keys, and the detected gaps.
type ServiceAudit struct {
	Service         string            `json:"service"`
	Live            LiveServiceConfig `json:"live"`
	ManifestEnvKeys []string          `json:"manifest_env_keys"`
	Gaps            []string          `json:"gaps,omitempty"`
	Notes           []string          `json:"notes,omitempty"`
}

// ReverseEngineerReport aggregates per-service audits for an environment.
type ReverseEngineerReport struct {
	Env      string         `json:"env"`
	Provider string         `json:"provider"`
	Project  string         `json:"project"`
	Region   string         `json:"region"`
	Services []ServiceAudit `json:"services"`
	Ok       bool           `json:"ok"`
}

// AuditService computes the gap report for one service, comparing the manifest
// declaration (env var keys) against the live Cloud Run revision. Pure, no I/O.
// Gaps: service missing in cloud; vpc_connector/egress absent on the live
// revision (the class of failure where a private resource is unreachable);
// env-key drift in either direction.
func AuditService(service string, manifestEnvKeys []string, live LiveServiceConfig) ServiceAudit {
	a := ServiceAudit{Service: service, Live: live, ManifestEnvKeys: manifestEnvKeys}
	if st := live.EffectiveState(); !live.Found || st != LiveStateRead {
		gap := "service not found in live cloud run"
		if st == LiveStateJobExistsNotRead {
			gap += " (a cloud run job with this runtime name exists; its config is not read)"
		}
		a.Gaps = append(a.Gaps, gap)
		return a
	}
	if live.VPCConnector == "" {
		a.Gaps = append(a.Gaps, "vpc_connector missing on live revision (sem rota para recursos privados)")
	}
	if live.VPCEgress == "" {
		a.Gaps = append(a.Gaps, "vpc_egress ausente na revisao viva")
	}
	liveSet := stringSet(live.EnvKeys)
	manSet := stringSet(manifestEnvKeys)
	for _, k := range manifestEnvKeys {
		if !liveSet[k] {
			a.Gaps = append(a.Gaps, "env key declarada no manifest e ausente na revisao viva: "+k)
		}
	}
	for _, k := range live.EnvKeys {
		if !manSet[k] {
			a.Gaps = append(a.Gaps, "env key na revisao viva e ausente no manifest: "+k)
		}
	}
	return a
}

func stringSet(ss []string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}
