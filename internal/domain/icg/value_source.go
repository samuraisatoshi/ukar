package icg

import (
	"encoding/json"
	"sort"
)

// ValueSource declares WHERE a config key's value comes from: a resource output
// in the ICG graph. This kills hand-typed manifests — the value is derived from
// the live/declared resource, not re-typed (EP-115 W4).
type ValueSource struct {
	Key         string `json:"key"`
	FromType    string `json:"from_type"`
	FromName    string `json:"from_name,omitempty"` // optional; empty = first entity of type
	OutputField string `json:"output_field"`        // "name" -> entity.Name; else metadata[field]
}

// Resolution is the outcome of resolving value-sources against the graph.
type Resolution struct {
	Resolved   map[string]string `json:"resolved"`
	Unresolved []string          `json:"unresolved,omitempty"`
}

// WellKnownValueSources is the canonical catalog of config keys whose values are
// derived from graph outputs (extend as more resources are modeled).
func WellKnownValueSources() []ValueSource {
	return []ValueSource{
		{Key: "VPC_CONNECTOR", FromType: "vpc_connector", OutputField: "name"},
		{Key: "CLOUD_NAT_IP", FromType: "nat", OutputField: "address"},
		{Key: "REDIS_HOST", FromType: "redis", OutputField: "host"},
		{Key: "ATLAS_URI", FromType: "atlas_cluster", OutputField: "connection_string"},
	}
}

// ResolveValues derives each source's value from the entities graph. A source
// with no matching entity/output goes to Unresolved (a key without a resolvable
// source — the gate signal). Pure, deterministic.
func ResolveValues(sources []ValueSource, entities []Entity) Resolution {
	res := Resolution{Resolved: map[string]string{}}
	for _, s := range sources {
		if v, ok := resolveOne(s, entities); ok {
			res.Resolved[s.Key] = v
		} else {
			res.Unresolved = append(res.Unresolved, s.Key)
		}
	}
	sort.Strings(res.Unresolved)
	return res
}

// RequiredKeyViolations is the deploy gate (EP-115 W4 AC3): every required config
// key MUST have a resolvable value-source in the graph. A required key that is
// Unresolved (no source resource declared) is a violation — the deploy must
// declare the source first, never hand-type the value. Returns the offending
// keys sorted; empty means the gate passes. Pure.
func RequiredKeyViolations(res Resolution, requiredKeys []string) []string {
	var out []string
	for _, k := range requiredKeys {
		if _, ok := res.Resolved[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func resolveOne(s ValueSource, entities []Entity) (string, bool) {
	for _, e := range entities {
		if e.TypeID != s.FromType {
			continue
		}
		if s.FromName != "" && e.Name != s.FromName {
			continue
		}
		if s.OutputField == "" || s.OutputField == "name" {
			if e.Name != "" {
				return e.Name, true
			}
			continue
		}
		if v := valueSourceMetaString(e.Metadata, s.OutputField); v != "" {
			return v, true
		}
	}
	return "", false
}

func valueSourceMetaString(raw json.RawMessage, field string) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if v, ok := m[field]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
