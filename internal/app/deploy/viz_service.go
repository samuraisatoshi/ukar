package depapp

import (
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// VizService produces deterministic Mermaid diagram strings from deploy domain
// values. It is pure: no I/O, no clock, no ports, no side effects. Every
// public method returns byte-identical output for the same input.
//
// Secret values are never emitted. EnvVar fields with Secret=true are masked
// as *** if they ever appear in a domain value passed to a renderer.
type VizService struct{}

// NewVizService returns a VizService ready for use.
func NewVizService() *VizService { return &VizService{} }

// canonicalStages is the ordered stage sequence rendered in PipelineTopology.
var canonicalStages = []deploy.Stage{
	deploy.StagePreflight,
	deploy.StageDeploy,
	deploy.StageVerify,
	deploy.StageDone,
}

// PipelineTopology renders a "graph LR" Mermaid diagram showing the canonical
// stage chain with the pipeline's current stage highlighted, plus an ordered
// history timeline appended as dotted-arrow nodes.
//
// The current stage receives class :::current for in-progress pipelines, or a
// status-specific class (status_promoted / status_failed / status_rolledback /
// status_cancelled) for terminal pipelines. No secret values are emitted.
func (v *VizService) PipelineTopology(p deploy.Pipeline) string {
	var b strings.Builder

	b.WriteString("graph LR\n")
	b.WriteString("  classDef current fill:#f90,stroke:#555,color:#fff\n")
	b.WriteString("  classDef status_promoted fill:#6a9,stroke:#555,color:#fff\n")
	b.WriteString("  classDef status_failed fill:#e55,stroke:#555,color:#fff\n")
	b.WriteString("  classDef status_rolledback fill:#a8a,stroke:#555,color:#fff\n")
	b.WriteString("  classDef status_cancelled fill:#888,stroke:#555,color:#fff\n")

	// Stage nodes in canonical order.
	b.WriteString("\n")
	for _, st := range canonicalStages {
		id := sanitizeID(string(st))
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", id, escapeLabel(string(st)))
	}

	// Linear chain: preflight --> deploy --> verify --> done.
	b.WriteString("\n  ")
	stageIDs := make([]string, len(canonicalStages))
	for i, st := range canonicalStages {
		stageIDs[i] = sanitizeID(string(st))
	}
	b.WriteString(strings.Join(stageIDs, " --> "))
	b.WriteString("\n")

	// Highlight current stage with the appropriate class.
	currentID := sanitizeID(string(p.Stage))
	cls := pipelineStatusClass(p.Status)
	if cls != "" {
		fmt.Fprintf(&b, "\n  %s:::%s\n", currentID, cls)
	} else {
		fmt.Fprintf(&b, "\n  %s:::current\n", currentID)
	}

	// History timeline — ordered by sequence (History is already ordered).
	if len(p.History) > 0 {
		b.WriteString("\n  %% History\n")
		for i, ev := range p.History {
			nodeID := fmt.Sprintf("H%d", i)
			label := escapeLabel(fmt.Sprintf("%s@%s", string(ev.Status), string(ev.Stage)))
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", nodeID, label)
		}
		if len(p.History) > 1 {
			hids := make([]string, len(p.History))
			for i := range p.History {
				hids[i] = fmt.Sprintf("H%d", i)
			}
			b.WriteString("  ")
			b.WriteString(strings.Join(hids, " -.-> "))
			b.WriteString("\n")
		}
	}

	return b.String()
}

// GateDashboard renders a "graph TD" Mermaid diagram with one subgraph per
// deployment stage and one node per gate. Blocking gates (pending or failed)
// receive class :::blocking. Evidence is included escaped and truncated.
//
// Gates are sorted by canonical stage order then by name for determinism.
// An empty input list produces a valid diagram with a placeholder node.
func (v *VizService) GateDashboard(gates []deploy.Gate) string {
	var b strings.Builder

	b.WriteString("graph TD\n")
	b.WriteString("  classDef blocking fill:#e55,stroke:#555,color:#fff\n")
	b.WriteString("  classDef passed fill:#6a9,stroke:#555,color:#fff\n")
	b.WriteString("  classDef skipped fill:#888,stroke:#555,color:#fff\n")

	if len(gates) == 0 {
		b.WriteString("  empty[\"no gates\"]\n")
		return b.String()
	}

	// Defensive copy + sort: canonical stage order, then name.
	sorted := make([]deploy.Gate, len(gates))
	copy(sorted, gates)
	sort.Slice(sorted, func(i, j int) bool {
		ri, rj := stageRank(sorted[i].Stage), stageRank(sorted[j].Stage)
		if ri != rj {
			return ri < rj
		}
		return sorted[i].Name < sorted[j].Name
	})

	// Group contiguous runs by stage (sorted guarantees contiguity).
	type group struct {
		stage deploy.Stage
		gates []deploy.Gate
	}
	var groups []group
	for _, g := range sorted {
		if len(groups) == 0 || groups[len(groups)-1].stage != g.Stage {
			groups = append(groups, group{stage: g.Stage})
		}
		groups[len(groups)-1].gates = append(groups[len(groups)-1].gates, g)
	}

	// Render one subgraph per stage.
	for _, grp := range groups {
		stageID := sanitizeID(string(grp.stage))
		stageLabel := escapeLabel(string(grp.stage))
		fmt.Fprintf(&b, "\n  subgraph %s_grp [\"%s\"]\n", stageID, stageLabel)
		for _, g := range grp.gates {
			nodeID := fmt.Sprintf("%s_%s", stageID, sanitizeID(g.Name))
			label := buildGateLabel(g)
			cls := gateClass(g)
			fmt.Fprintf(&b, "    %s[\"%s\"]:::%s\n", nodeID, label, cls)
		}
		b.WriteString("  end\n")
	}

	return b.String()
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// sanitizeID converts s to a valid Mermaid node identifier: only
// alphanumeric, hyphen, and underscore are kept; spaces become underscores.
// Returns "node" when the result would be empty.
func sanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "node"
	}
	return b.String()
}

// escapeLabel makes s safe for use inside a Mermaid double-quoted label:
// newlines become <br/>, carriage returns are stripped, double-quotes become
// single-quotes, and the string is truncated at 80 runes with an ellipsis.
func escapeLabel(s string) string {
	const maxRunes = 80
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "<br/>")
	s = strings.ReplaceAll(s, `"`, "'")
	runes := []rune(s)
	if len(runes) > maxRunes {
		s = string(runes[:maxRunes]) + "…"
	}
	return s
}

// buildGateLabel assembles the multi-line label for a gate node. Evidence is
// escaped. No secret values are included: Gate.Evidence is a user-supplied
// justification string, not a manifest EnvVar.
func buildGateLabel(g deploy.Gate) string {
	parts := []string{
		escapeLabel(g.Name),
		"Status: " + string(g.Status),
	}
	if g.Evidence != "" {
		parts = append(parts, "Evidence: "+escapeLabel(g.Evidence))
	}
	return strings.Join(parts, "<br/>")
}

// gateClass returns the Mermaid class name for the gate node.
func gateClass(g deploy.Gate) string {
	if g.Blocks() {
		return "blocking"
	}
	switch g.Status {
	case deploy.GateStatusPassed:
		return "passed"
	case deploy.GateStatusSkipped:
		return "skipped"
	default:
		return "blocking"
	}
}

// pipelineStatusClass returns the Mermaid class name for a terminal pipeline
// status, or an empty string for non-terminal statuses (use "current").
func pipelineStatusClass(s deploy.PipelineStatus) string {
	switch s {
	case deploy.PipelineStatusPromoted:
		return "status_promoted"
	case deploy.PipelineStatusFailed:
		return "status_failed"
	case deploy.PipelineStatusRolledBack:
		return "status_rolledback"
	case deploy.PipelineStatusCancelled:
		return "status_cancelled"
	default:
		return ""
	}
}

// stageRank assigns a canonical ordinal to a Stage for stable sort order.
func stageRank(s deploy.Stage) int {
	switch s {
	case deploy.StagePreflight:
		return 0
	case deploy.StageDeploy:
		return 1
	case deploy.StageVerify:
		return 2
	case deploy.StageDone:
		return 3
	default:
		return 4
	}
}
