package deploy

import "sort"

// ParityViolation reports env-var keys that a service declares in other envs but
// is missing in this one.
type ParityViolation struct {
	Service     string   `json:"service"`
	Env         string   `json:"env"`
	MissingKeys []string `json:"missing_keys"`
}

// ParityReport is the cross-env manifest key-parity result. Ok=false means at
// least one env is missing a key present in a peer env of the same service.
type ParityReport struct {
	Ok         bool              `json:"ok"`
	Violations []ParityViolation `json:"violations,omitempty"`
}

// CheckKeyParity flags env-var keys present for a service in some envs but
// absent in others (the qa.yaml-incompleto class). Compares the KEY SET only,
// never values. Services present in a single env are skipped (no peer to
// compare). Pure, deterministic (violations sorted by service then env).
func CheckKeyParity(manifests []Manifest) ParityReport {
	byService := map[string]map[string]map[string]bool{}
	for _, m := range manifests {
		env := string(m.Env)
		if byService[m.Service] == nil {
			byService[m.Service] = map[string]map[string]bool{}
		}
		if byService[m.Service][env] == nil {
			byService[m.Service][env] = map[string]bool{}
		}
		for _, ev := range m.EnvVars {
			if ev.Key != "" {
				byService[m.Service][env][ev.Key] = true
			}
		}
	}

	rep := ParityReport{Ok: true}
	for service, envs := range byService {
		if len(envs) < 2 {
			continue
		}
		union := map[string]bool{}
		for _, keys := range envs {
			for k := range keys {
				union[k] = true
			}
		}
		for env, keys := range envs {
			var missing []string
			for k := range union {
				if !keys[k] {
					missing = append(missing, k)
				}
			}
			if len(missing) > 0 {
				sort.Strings(missing)
				rep.Ok = false
				rep.Violations = append(rep.Violations, ParityViolation{Service: service, Env: env, MissingKeys: missing})
			}
		}
	}
	sort.Slice(rep.Violations, func(i, j int) bool {
		if rep.Violations[i].Service != rep.Violations[j].Service {
			return rep.Violations[i].Service < rep.Violations[j].Service
		}
		return rep.Violations[i].Env < rep.Violations[j].Env
	})
	return rep
}

// OwnershipIssue reports a cross-component governance problem (EP-117 W4).
type OwnershipIssue struct {
	Service   string   `json:"service"`
	Kind      string   `json:"kind"` // "ownership-collision" | "consumer-drift"
	Detail    string   `json:"detail"`
	Owners    []string `json:"owners,omitempty"`
	Consumers []string `json:"consumers,omitempty"`
}

// OwnershipParityReport is the cross-component ownership consistency result.
type OwnershipParityReport struct {
	Ok     bool             `json:"ok"`
	Issues []OwnershipIssue `json:"issues,omitempty"`
}

// CheckOwnershipParity flags cross-component governance problems (EP-117 W4):
//   - ownership-collision: a service is owned by more than one distinct workspace
//     (breaks the shared (scope,service,env) keying assumption).
//   - consumer-drift: a service that has consumers also has env-var key parity
//     violations, so its consumers depend on config that drifts across envs.
//
// Pure and deterministic (issues sorted by service then kind).
func CheckOwnershipParity(manifests []Manifest) OwnershipParityReport {
	owners := map[string]map[string]bool{}    // service → owner set
	consumers := map[string]map[string]bool{} // service → consumer set
	for _, m := range manifests {
		if m.OwnerWorkspaceID != "" {
			if owners[m.Service] == nil {
				owners[m.Service] = map[string]bool{}
			}
			owners[m.Service][m.OwnerWorkspaceID] = true
		}
		for _, c := range m.Consumers {
			if c == "" {
				continue
			}
			if consumers[m.Service] == nil {
				consumers[m.Service] = map[string]bool{}
			}
			consumers[m.Service][c] = true
		}
	}

	driftServices := map[string]bool{}
	for _, v := range CheckKeyParity(manifests).Violations {
		driftServices[v.Service] = true
	}

	rep := OwnershipParityReport{Ok: true}
	for service, ownerSet := range owners {
		if len(ownerSet) > 1 {
			rep.Ok = false
			rep.Issues = append(rep.Issues, OwnershipIssue{
				Service: service, Kind: "ownership-collision",
				Detail: "service is owned by more than one workspace; shared config keying requires a single owner",
				Owners: sortedKeys(ownerSet),
			})
		}
	}
	for service := range driftServices {
		if cs := consumers[service]; len(cs) > 0 {
			rep.Ok = false
			rep.Issues = append(rep.Issues, OwnershipIssue{
				Service: service, Kind: "consumer-drift",
				Detail:    "service has cross-env key parity violations that affect its consumers",
				Consumers: sortedKeys(cs),
			})
		}
	}
	sort.Slice(rep.Issues, func(i, j int) bool {
		if rep.Issues[i].Service != rep.Issues[j].Service {
			return rep.Issues[i].Service < rep.Issues[j].Service
		}
		return rep.Issues[i].Kind < rep.Issues[j].Kind
	})
	return rep
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
