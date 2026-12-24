package contract

import (
	"sort"
	"strings"
)

// required_env.go — CD-CONTRACT-REQUIRED-ENV. A canonical contract may
// declare, per LOGICAL target service, the env var keys any deployment of
// that service must carry in its manifest. deploy_preflight consumes this as
// the blocking check `contract-required-env` — the declarative complement to
// the heuristic env-var-scan (which can only see reads it can parse).

// NormalizeRequiredEnv returns a canonical copy of a required_env
// declaration: empty service names and empty keys are dropped, keys are
// deduplicated and sorted. An empty/nil input yields nil — "no declaration",
// never an empty-but-present map (hash stability for pre-existing contracts).
func NormalizeRequiredEnv(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := map[string][]string{}
	for svc, keys := range in {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			continue
		}
		seen := map[string]bool{}
		var norm []string
		for _, k := range keys {
			k = strings.TrimSpace(k)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			norm = append(norm, k)
		}
		if len(norm) == 0 {
			continue
		}
		sort.Strings(norm)
		out[svc] = norm
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CanonicalRequiredEnv serializes a NORMALIZED declaration deterministically
// for content hashing: "svc1=K1,K2;svc2=K3" with services sorted. Empty
// declaration serializes to "" — pre-existing contracts keep their hash.
func CanonicalRequiredEnv(in map[string][]string) string {
	if len(in) == 0 {
		return ""
	}
	svcs := make([]string, 0, len(in))
	for svc := range in {
		svcs = append(svcs, svc)
	}
	sort.Strings(svcs)
	var b strings.Builder
	for i, svc := range svcs {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(svc)
		b.WriteByte('=')
		b.WriteString(strings.Join(in[svc], ","))
	}
	return b.String()
}
