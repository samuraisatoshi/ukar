package iacapp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// VizService generates deterministic Mermaid diagram strings from iac domain
// values. It holds no state, has no ports, performs no I/O, and never calls
// time.Now. All inputs are pure Go values already produced by the service
// layer; the output is a string ready to paste into an Azure DevOps wiki
// block (`::: mermaid`).
//
// Security invariant: values of Secret config keys and fields whose name
// suggests a credential (contains "secret", "password", or "token",
// case-insensitive) are NEVER emitted — they are replaced with ***.
//
// Determinism invariant: all map and slice iterations are sorted before
// output so that the same input always yields byte-identical output.
type VizService struct{}

// NewVizService returns a zero-value VizService ready for use.
func NewVizService() VizService { return VizService{} }

// sanitizeID maps every character outside [A-Za-z0-9_] to '_', producing a
// valid Mermaid node identifier. Empty input returns an empty string.
func sanitizeID(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') ||
			(r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, s)
}

// isSecretField reports whether the field name suggests a secret credential.
// It returns true when the lowercased field contains "secret", "password",
// or "token".
func isSecretField(field string) bool {
	lower := strings.ToLower(field)
	return strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "token")
}

// envStrings converts a []ConfigEnv to a sorted []string helper.
func envStrings(envs []iac.ConfigEnv) []string {
	out := make([]string, len(envs))
	for i, e := range envs {
		out[i] = string(e)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// Topology
// ---------------------------------------------------------------------------

// Topology returns a "graph TD" Mermaid flowchart: one node per domain
// (id = sanitizeID(name), label = "name\nstatus") and one directed edge
// dep --> domain for each DependsOn entry.
//
// Domains are emitted sorted by Name. Each domain's deps are sorted by name
// before edges are emitted.
func (v VizService) Topology(domains []iac.IaCDomain) string {
	sorted := make([]iac.IaCDomain, len(domains))
	copy(sorted, domains)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	var b strings.Builder
	b.WriteString("graph TD\n")

	// Nodes first.
	for _, d := range sorted {
		fmt.Fprintf(&b, "    %s[\"%s\\n%s\"]\n",
			sanitizeID(d.Name), d.Name, string(d.Status))
	}

	// Edges: dep --> domain (dependency must be applied before domain).
	for _, d := range sorted {
		id := sanitizeID(d.Name)
		deps := make([]string, len(d.DependsOn))
		copy(deps, d.DependsOn)
		sort.Strings(deps)
		for _, dep := range deps {
			fmt.Fprintf(&b, "    %s --> %s\n", sanitizeID(dep), id)
		}
	}

	return b.String()
}

// ---------------------------------------------------------------------------
// ConfigGraph
// ---------------------------------------------------------------------------

// ConfigGraph returns a "graph LR" Mermaid flowchart with one subgraph per
// environment and one node per config key present in that environment.
//
// Node label format: "KEY_NAME\nvalue" (or "***" for Secret keys — the actual
// value is NEVER emitted). Sorted by env (alphabetically) then key name.
func (v VizService) ConfigGraph(matrix iac.ConfigMatrix, envs []iac.ConfigEnv) string {
	sortedEnvs := make([]iac.ConfigEnv, len(envs))
	copy(sortedEnvs, envs)
	sort.Slice(sortedEnvs, func(i, j int) bool {
		return string(sortedEnvs[i]) < string(sortedEnvs[j])
	})

	names := make([]string, 0, len(matrix))
	for name := range matrix {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("graph LR\n")

	for _, env := range sortedEnvs {
		envStr := string(env)
		fmt.Fprintf(&b, "    subgraph %s\n", envStr)
		for _, name := range names {
			envMap, ok := matrix[name]
			if !ok {
				continue
			}
			key, ok := envMap[env]
			if !ok {
				continue
			}
			value := key.Value
			if key.Secret {
				value = "***"
			}
			nodeID := sanitizeID(envStr + "_" + name)
			fmt.Fprintf(&b, "        %s[\"%s\\n%s\"]\n", nodeID, name, value)
		}
		b.WriteString("    end\n")
	}

	return b.String()
}

// ---------------------------------------------------------------------------
// ParityMatrix
// ---------------------------------------------------------------------------

// ParityMatrix returns a "graph LR" Mermaid flowchart that visualises config
// parity gaps. For each key in results:
//   - One key node labelled with the key name.
//   - "--Missing-->" edges to envs where the key is absent.
//   - "--Divergent-->" edges to envs where the non-secret value diverges.
//
// Env nodes are emitted first (sorted alphabetically), then key nodes sorted
// by Name. Missing and Divergent env lists are each sorted before emission.
func (v VizService) ParityMatrix(results []iac.ParityResult, envs []iac.ConfigEnv) string {
	sorted := make([]iac.ParityResult, len(results))
	copy(sorted, results)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	var b strings.Builder
	b.WriteString("graph LR\n")

	// Env nodes.
	for _, env := range envStrings(envs) {
		fmt.Fprintf(&b, "    %s[\"%s\"]\n", sanitizeID(env), env)
	}

	// Key nodes + labeled edges.
	for _, r := range sorted {
		keyID := sanitizeID(r.Name)
		fmt.Fprintf(&b, "    %s[\"%s\"]\n", keyID, r.Name)

		for _, env := range envStrings(r.Missing) {
			fmt.Fprintf(&b, "    %s --Missing--> %s\n", keyID, sanitizeID(env))
		}
		for _, env := range envStrings(r.Divergent) {
			fmt.Fprintf(&b, "    %s --Divergent--> %s\n", keyID, sanitizeID(env))
		}
	}

	return b.String()
}

// ---------------------------------------------------------------------------
// DriftDashboard
// ---------------------------------------------------------------------------

// DriftDashboard returns a "graph TD" Mermaid flowchart: one node per Drift
// entry showing the resource name, kind, and (for Changed drifts) field +
// want/got values. When report.Clean() is true, a single "Clean" node is
// emitted instead.
//
// Secret masking: if a Changed drift's Field contains "secret", "password",
// or "token" (case-insensitive), both Want and Got are replaced with *** and
// the real values are never written to the output.
func (v VizService) DriftDashboard(report iac.DriftReport) string {
	var b strings.Builder
	b.WriteString("graph TD\n")

	if report.Clean() {
		b.WriteString("    clean[\"Clean — no drift detected\"]\n")
		return b.String()
	}

	for i, d := range report.Drifts {
		nodeID := fmt.Sprintf("d%d", i)
		var label string
		if d.Kind == iac.DriftKindChanged && d.Field != "" {
			want, got := d.Want, d.Got
			if isSecretField(d.Field) {
				want, got = "***", "***"
			}
			label = fmt.Sprintf("%s [%s]\\nField: %s\\nWant: %s\\nGot: %s",
				d.Resource, string(d.Kind), d.Field, want, got)
		} else {
			label = fmt.Sprintf("%s [%s]", d.Resource, string(d.Kind))
		}
		fmt.Fprintf(&b, "    %s[\"%s\"]\n", nodeID, label)
	}

	return b.String()
}
