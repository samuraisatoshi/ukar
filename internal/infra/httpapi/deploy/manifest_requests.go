package deployhttp

// Request types of the deploy.manifest-* tools. Split out of manifest.go (LOC
// guardrail, CD-DEPLOY-MANIFEST-SET-SA): the handlers stay in manifest.go.

// manifestSaveReq wraps the manifest DTO under the "manifest" key, matching the
// deploy.manifest-save MCP tool wire format ({"manifest":{...}}). The body is a
// snake_case manifestDTO (see dto.go) — NOT the raw untagged domain struct — and
// is converted via fromManifestDTO. Embedding deploy.Manifest directly (the prior
// form) silently dropped every field: the wire body nests under "manifest", so the
// promoted top-level fields never matched and an empty manifest was persisted.
type manifestSaveReq struct {
	Manifest manifestDTO `json:"manifest"`
}

type manifestEnvVarReq struct {
	Service string        `json:"service"`
	Env     string        `json:"env"`
	Key     string        `json:"key"`      // for Remove
	DryRun  bool          `json:"dry_run"`  // when true: gate check only, no mutation
	EnvVar  envVarInput   `json:"env_var"`  // single Add
	EnvVars []envVarInput `json:"env_vars"` // bulk Add (atomic; takes precedence over env_var)
}

// envVarInput is one env var entry in an add-env-var request (single or bulk).
type envVarInput struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

type manifestFlagReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Name    string `json:"name"` // for Remove
	Flag    struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	} `json:"flag"` // for Add
}

type manifestServiceReq struct {
	Service     string `json:"service"`
	Env         string `json:"env"`
	DryRun      bool   `json:"dry_run"`
	ServiceSpec struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"service_spec"`
}

type manifestSAReq struct {
	Service        string `json:"service"`
	Env            string `json:"env"`
	ServiceAccount string `json:"service_account"`
}

type manifestIAMReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Binding struct {
		Member string `json:"member"`
		Role   string `json:"role"`
	} `json:"binding"`
}

type manifestNetworkReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Network struct {
		VPC             string `json:"vpc"`
		Subnet          string `json:"subnet"`
		IngressInternal bool   `json:"ingress_internal"`
	} `json:"network"`
}

type manifestWorkloadReq struct {
	Service  string `json:"service"`
	Env      string `json:"env"`
	Workload struct {
		CPU          string `json:"cpu"`
		Memory       string `json:"memory"`
		MinInstances int    `json:"min_instances"`
		MaxInstances int    `json:"max_instances"`
	} `json:"workload"`
}

type manifestUseGroupsReq struct {
	Service   string `json:"service"`
	Env       string `json:"env"`
	UseGroups bool   `json:"use_groups"`
}
