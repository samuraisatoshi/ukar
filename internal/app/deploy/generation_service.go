package depapp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// GenerationService renders deploy manifests and pipeline skeletons as
// deterministic, human-readable strings. All rendering is pure (no I/O, no
// clock, no side effects). Secret values are always masked as *** in output.
type GenerationService struct{}

// NewGenerationService returns a GenerationService ready for use.
func NewGenerationService() *GenerationService { return &GenerationService{} }

// maskValue returns *** when secret is true and v is non-empty, otherwise
// returns v unchanged. An empty secret reference has nothing to mask.
func maskValue(v string, secret bool) string {
	if secret && v != "" {
		return "***"
	}
	return v
}

// RenderManifest produces a stable YAML-like text representation of m with all
// secret values masked. Slices are sorted before rendering so the same logical
// manifest always produces byte-identical output.
func (g *GenerationService) RenderManifest(m deploy.Manifest) string {
	var b strings.Builder

	fmt.Fprintf(&b, "service: %s\n", m.Service)
	fmt.Fprintf(&b, "env: %s\n", string(m.Env))
	fmt.Fprintf(&b, "image: %s\n", m.Image)
	fmt.Fprintf(&b, "use_groups: %v\n", m.UseGroups)

	// env_vars — sort by key for determinism; mask secret values.
	if len(m.EnvVars) > 0 {
		envVars := make([]deploy.EnvVar, len(m.EnvVars))
		copy(envVars, m.EnvVars)
		sort.Slice(envVars, func(i, j int) bool { return envVars[i].Key < envVars[j].Key })
		fmt.Fprintf(&b, "env_vars:\n")
		for _, ev := range envVars {
			fmt.Fprintf(&b, "  - key: %s\n", ev.Key)
			fmt.Fprintf(&b, "    value: %s\n", maskValue(ev.Value, ev.Secret))
			fmt.Fprintf(&b, "    secret: %v\n", ev.Secret)
		}
	}

	// services — sort by name.
	if len(m.Services) > 0 {
		svcs := make([]deploy.ServiceSpec, len(m.Services))
		copy(svcs, m.Services)
		sort.Slice(svcs, func(i, j int) bool { return svcs[i].Name < svcs[j].Name })
		fmt.Fprintf(&b, "services:\n")
		for _, svc := range svcs {
			fmt.Fprintf(&b, "  - name: %s\n", svc.Name)
			if svc.Version != "" {
				fmt.Fprintf(&b, "    version: %s\n", svc.Version)
			}
		}
	}

	// flags — sort by name.
	if len(m.Flags) > 0 {
		flags := make([]deploy.Flag, len(m.Flags))
		copy(flags, m.Flags)
		sort.Slice(flags, func(i, j int) bool { return flags[i].Name < flags[j].Name })
		fmt.Fprintf(&b, "flags:\n")
		for _, f := range flags {
			fmt.Fprintf(&b, "  - name: %s\n", f.Name)
			fmt.Fprintf(&b, "    enabled: %v\n", f.Enabled)
		}
	}

	// iam — sort by member then role.
	if len(m.IAM) > 0 {
		iam := make([]deploy.IAMBinding, len(m.IAM))
		copy(iam, m.IAM)
		sort.Slice(iam, func(i, j int) bool {
			if iam[i].Member != iam[j].Member {
				return iam[i].Member < iam[j].Member
			}
			return iam[i].Role < iam[j].Role
		})
		fmt.Fprintf(&b, "iam:\n")
		for _, binding := range iam {
			fmt.Fprintf(&b, "  - member: %s\n", binding.Member)
			fmt.Fprintf(&b, "    role: %s\n", binding.Role)
		}
	}

	// service_accounts — sort.
	if len(m.ServiceAccounts) > 0 {
		sas := make([]string, len(m.ServiceAccounts))
		copy(sas, m.ServiceAccounts)
		sort.Strings(sas)
		fmt.Fprintf(&b, "service_accounts:\n")
		for _, sa := range sas {
			fmt.Fprintf(&b, "  - %s\n", sa)
		}
	}

	// subscriptions — sort.
	if len(m.Subscriptions) > 0 {
		subs := make([]string, len(m.Subscriptions))
		copy(subs, m.Subscriptions)
		sort.Strings(subs)
		fmt.Fprintf(&b, "subscriptions:\n")
		for _, sub := range subs {
			fmt.Fprintf(&b, "  - %s\n", sub)
		}
	}

	// network — emit only when at least one field is set.
	net := m.Network
	if net.VPC != "" || net.Subnet != "" || net.IngressInternal {
		fmt.Fprintf(&b, "network:\n")
		fmt.Fprintf(&b, "  vpc: %s\n", net.VPC)
		fmt.Fprintf(&b, "  subnet: %s\n", net.Subnet)
		fmt.Fprintf(&b, "  ingress_internal: %v\n", net.IngressInternal)
	}

	// workload — emit only when at least one field is set.
	wl := m.Workload
	if wl.CPU != "" || wl.Memory != "" || wl.MinInstances != 0 || wl.MaxInstances != 0 {
		fmt.Fprintf(&b, "workload:\n")
		fmt.Fprintf(&b, "  cpu: %s\n", wl.CPU)
		fmt.Fprintf(&b, "  memory: %s\n", wl.Memory)
		fmt.Fprintf(&b, "  min_instances: %d\n", wl.MinInstances)
		fmt.Fprintf(&b, "  max_instances: %d\n", wl.MaxInstances)
	}

	return b.String()
}

// RenderPipelineSkeleton produces a deterministic pipeline skeleton document
// for m. The output format depends on m.WorkloadType: go-binary services receive
// a Go build/package/publish skeleton; all other types receive the canonical
// cloud-service skeleton (preflight → deploy → verify → done).
func (g *GenerationService) RenderPipelineSkeleton(m deploy.Manifest) string {
	if m.EffectiveWorkloadType() == deploy.WorkloadGoBinary {
		return g.renderGoBinaryPipeline(m)
	}
	return g.renderCloudPipeline(m)
}

// renderCloudPipeline renders the canonical cloud-service stages.
// Extracted from the original RenderPipelineSkeleton — no behaviour change.
func (g *GenerationService) renderCloudPipeline(m deploy.Manifest) string {
	var b strings.Builder

	fmt.Fprintf(&b, "pipeline:\n")
	fmt.Fprintf(&b, "  service: %s\n", m.Service)
	fmt.Fprintf(&b, "  env: %s\n", string(m.Env))
	fmt.Fprintf(&b, "  image: %s\n", m.Image)
	fmt.Fprintf(&b, "  stages:\n")

	stages := []struct {
		name string
		desc string
	}{
		{string(deploy.StagePreflight), "validate manifest; run pre-deploy gate checks"},
		{string(deploy.StageDeploy), "apply manifest to target environment"},
		{string(deploy.StageVerify), "run post-deploy health checks and smoke tests"},
		{string(deploy.StageDone), "pipeline complete; all stages passed"},
	}

	for _, st := range stages {
		fmt.Fprintf(&b, "    - name: %s\n", st.name)
		fmt.Fprintf(&b, "      description: %s\n", st.desc)
	}

	return b.String()
}

// renderGoBinaryPipeline renders a pipeline skeleton for cross-platform Go
// binary services: validate → build → package → publish.
func (g *GenerationService) renderGoBinaryPipeline(m deploy.Manifest) string {
	return fmt.Sprintf(`pipeline:
  service: %s
  env: %s
  workload_type: go-binary
  stages:
    - name: validate
      description: go vet -mod=mod ./... && go test -mod=mod -count=1 ./...
    - name: build
      description: ./build.sh $(VERSION) — cross-compile darwin/linux/windows amd64+arm64
    - name: package
      description: ./scripts/package.sh --version $(VERSION) — assemble release archives
    - name: publish
      description: packaging/package-npm.sh + npm publish @ukar/* to Azure Artifacts (tag-triggered only)
`, m.Service, string(m.Env))
}
