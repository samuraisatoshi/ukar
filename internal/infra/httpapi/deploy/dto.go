package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// ---------------------------------------------------------------------------
// Manifest DTO — snake_case boundary type (CD-714)
//
// deploy.Manifest and its nested structs are persisted as JSONB (PgDeployManifestRepo
// json.Marshal/Unmarshal the whole struct). Changing json tags on the domain struct
// would break deserialisation of existing rows. We therefore project to a DTO at
// the HTTP boundary only; the domain struct is left untagged.
// ---------------------------------------------------------------------------

// serviceSpecDTO is the snake_case HTTP projection of deploy.ServiceSpec.
type serviceSpecDTO struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// envVarDTO is the snake_case HTTP projection of deploy.EnvVar.
type envVarDTO struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Secret      bool   `json:"secret"`
	PlaintextOK bool   `json:"plaintext_ok,omitempty"`
}

// paramRefDTO is the snake_case HTTP projection of deploy.ParamRef.
type paramRefDTO struct {
	Key       string `json:"key"`
	Reference string `json:"reference"`
}

// flagDTO is the snake_case HTTP projection of deploy.Flag.
type flagDTO struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// iamBindingDTO is the snake_case HTTP projection of deploy.IAMBinding.
type iamBindingDTO struct {
	Member string `json:"member"`
	Role   string `json:"role"`
}

// networkSpecDTO is the snake_case HTTP projection of deploy.NetworkSpec.
type networkSpecDTO struct {
	VPC             string `json:"vpc"`
	Subnet          string `json:"subnet"`
	IngressInternal bool   `json:"ingress_internal"`
}

// workloadSpecDTO is the snake_case HTTP projection of deploy.WorkloadSpec.
type workloadSpecDTO struct {
	CPU          string `json:"cpu"`
	Memory       string `json:"memory"`
	MinInstances int    `json:"min_instances"`
	MaxInstances int    `json:"max_instances"`
}

// manifestDTO is the snake_case HTTP projection of deploy.Manifest.
type manifestDTO struct {
	WorkloadType    string           `json:"workload_type,omitempty"`
	Service         string           `json:"service"`
	RuntimeName     string           `json:"runtime_name,omitempty"`
	AuthMode        string           `json:"auth_mode,omitempty"` // CD-DEPLOY-LIVE-INGRESS-AUTH: iam, app or public; empty is unknown
	Env             string           `json:"env"`
	Image           string           `json:"image"`
	Services        []serviceSpecDTO `json:"services"`
	EnvVars         []envVarDTO      `json:"env_vars"`
	Params          []paramRefDTO    `json:"params"`
	Flags           []flagDTO        `json:"flags"`
	IAM             []iamBindingDTO  `json:"iam"`
	ServiceAccounts []string         `json:"service_accounts"`
	Subscriptions   []string         `json:"subscriptions"`
	Network         networkSpecDTO   `json:"network"`
	Workload        workloadSpecDTO  `json:"workload"`
	UseGroups       bool             `json:"use_groups"`
	// Ownership (EP-117): owner_workspace_id, consumers, platform_owned, flat.
	shared.Ownership
}

// toManifestDTO converts a deploy.Manifest (already masked by maskManifestSecrets
// if needed) to its snake_case HTTP DTO.
func toManifestDTO(m deploy.Manifest) manifestDTO {
	svcs := make([]serviceSpecDTO, len(m.Services))
	for i, s := range m.Services {
		svcs[i] = serviceSpecDTO{Name: s.Name, Version: s.Version}
	}

	vars := make([]envVarDTO, len(m.EnvVars))
	for i, ev := range m.EnvVars {
		vars[i] = envVarDTO{Key: ev.Key, Value: ev.Value, Secret: ev.Secret, PlaintextOK: ev.PlaintextOK}
	}

	params := make([]paramRefDTO, len(m.Params))
	for i, p := range m.Params {
		params[i] = paramRefDTO{Key: p.Key, Reference: p.Reference}
	}

	flags := make([]flagDTO, len(m.Flags))
	for i, f := range m.Flags {
		flags[i] = flagDTO{Name: f.Name, Enabled: f.Enabled}
	}

	iam := make([]iamBindingDTO, len(m.IAM))
	for i, b := range m.IAM {
		iam[i] = iamBindingDTO{Member: b.Member, Role: b.Role}
	}

	sas := m.ServiceAccounts
	if sas == nil {
		sas = []string{}
	}

	subs := m.Subscriptions
	if subs == nil {
		subs = []string{}
	}

	return manifestDTO{
		WorkloadType:    string(m.WorkloadType),
		Service:         m.Service,
		RuntimeName:     m.RuntimeName,
		AuthMode:        string(m.AuthMode),
		Env:             string(m.Env),
		Image:           m.Image,
		Services:        svcs,
		EnvVars:         vars,
		Params:          params,
		Flags:           flags,
		IAM:             iam,
		ServiceAccounts: sas,
		Subscriptions:   subs,
		Network: networkSpecDTO{
			VPC:             m.Network.VPC,
			Subnet:          m.Network.Subnet,
			IngressInternal: m.Network.IngressInternal,
		},
		Workload: workloadSpecDTO{
			CPU:          m.Workload.CPU,
			Memory:       m.Workload.Memory,
			MinInstances: m.Workload.MinInstances,
			MaxInstances: m.Workload.MaxInstances,
		},
		UseGroups: m.UseGroups,
		Ownership: m.Ownership,
	}
}

// fromManifestDTO converts a snake_case HTTP manifestDTO back into a
// deploy.Manifest. It is the inverse of toManifestDTO and is used by
// deploy.manifest-save to decode the wire body (the MCP tool sends the manifest
// under a "manifest" key as this snake_case shape). Without it, the handler
// decoded into the raw untagged domain struct and persisted an empty manifest.
func fromManifestDTO(d manifestDTO) deploy.Manifest {
	svcs := make([]deploy.ServiceSpec, len(d.Services))
	for i, s := range d.Services {
		svcs[i] = deploy.ServiceSpec{Name: s.Name, Version: s.Version}
	}

	vars := make([]deploy.EnvVar, len(d.EnvVars))
	for i, ev := range d.EnvVars {
		vars[i] = deploy.EnvVar{Key: ev.Key, Value: ev.Value, Secret: ev.Secret, PlaintextOK: ev.PlaintextOK}
	}

	params := make([]deploy.ParamRef, len(d.Params))
	for i, p := range d.Params {
		params[i] = deploy.ParamRef{Key: p.Key, Reference: p.Reference}
	}

	flags := make([]deploy.Flag, len(d.Flags))
	for i, f := range d.Flags {
		flags[i] = deploy.Flag{Name: f.Name, Enabled: f.Enabled}
	}

	iam := make([]deploy.IAMBinding, len(d.IAM))
	for i, b := range d.IAM {
		iam[i] = deploy.IAMBinding{Member: b.Member, Role: b.Role}
	}

	return deploy.Manifest{
		WorkloadType:    deploy.WorkloadType(d.WorkloadType),
		Service:         d.Service,
		RuntimeName:     d.RuntimeName,
		AuthMode:        deploy.AuthMode(d.AuthMode),
		Env:             deploy.Env(d.Env),
		Image:           d.Image,
		Services:        svcs,
		EnvVars:         vars,
		Params:          params,
		Flags:           flags,
		IAM:             iam,
		ServiceAccounts: d.ServiceAccounts,
		Subscriptions:   d.Subscriptions,
		Network: deploy.NetworkSpec{
			VPC:             d.Network.VPC,
			Subnet:          d.Network.Subnet,
			IngressInternal: d.Network.IngressInternal,
		},
		Workload: deploy.WorkloadSpec{
			CPU:          d.Workload.CPU,
			Memory:       d.Workload.Memory,
			MinInstances: d.Workload.MinInstances,
			MaxInstances: d.Workload.MaxInstances,
		},
		UseGroups: d.UseGroups,
		Ownership: d.Ownership,
	}
}
