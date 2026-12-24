package secsurface

// export.go — canonical JSON and Mermaid export of the decision trees, and the report key (CD-SECSURF-ONTOLOGY).

import (
	"encoding/json"
	"fmt"
	"strings"
)

// TreeExport is the canonical export: the hashes of its inputs and the trees in sorted order.
type TreeExport struct {
	RulesHash string `json:"rules_hash"`
	TBoxHash  string `json:"tbox_hash"`
	Trees     []Tree `json:"trees"`
}

// ExportJSON gives the canonical bytes. Trees hold only slices in a fixed order, so equal inputs give equal bytes.
func (rs RuleSet) ExportJSON(trees []Tree) ([]byte, error) {
	b, err := json.Marshal(TreeExport{RulesHash: rs.hash, TBoxHash: rs.tbox.Hash, Trees: trees})
	if err != nil {
		return nil, fmt.Errorf("secsurface: export trees: %w", err)
	}
	return append(b, '\n'), nil
}

// Mermaid gives the tree as a Mermaid flowchart. Node ids follow a depth-first order, so the text is stable.
func (t Tree) Mermaid() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "flowchart TD\n  %%%% %s / %s\n", t.Platform, t.Type)
	next := 0
	var walk func(n *Node) string
	walk = func(n *Node) string {
		id := fmt.Sprintf("n%d", next)
		next++
		if n.Leaf != nil {
			text := "checks: " + listOrNone(n.Leaf.Checks)
			if len(n.Leaf.Unknown) > 0 {
				text += "<br/>unknown: " + strings.Join(n.Leaf.Unknown, ", ")
			}
			fmt.Fprintf(&sb, "  %s[\"%s\"]\n", id, mermaidText(text))
			return id
		}
		fmt.Fprintf(&sb, "  %s{\"%s\"}\n", id, mermaidText(n.Question))
		for _, b := range n.Branches {
			child := walk(b.Node)
			fmt.Fprintf(&sb, "  %s -->|%s| %s\n", id, mermaidText(b.Value), child)
		}
		return id
	}
	walk(t.Root)
	return sb.String()
}

func listOrNone(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}

// mermaidText removes the characters that end a Mermaid label.
func mermaidText(s string) string {
	return strings.NewReplacer(`"`, "'", "|", "/", "\n", " ").Replace(s)
}

// ReportKey identifies a security report. Equal keys mean equal inputs, so they must give equal verdicts.
type ReportKey struct {
	Workspace string `json:"workspace"`
	SHA       string `json:"sha"`
	PackHash  string `json:"pack_hash"`
	TBoxHash  string `json:"tbox_hash"`
}

// ReportKeyFor builds the key of a report on one commit with this rule set. Each part is required.
func (rs RuleSet) ReportKeyFor(workspace, sha string) (ReportKey, error) {
	k := ReportKey{Workspace: workspace, SHA: sha, PackHash: rs.hash, TBoxHash: rs.tbox.Hash}
	if k.Workspace == "" || k.SHA == "" || k.PackHash == "" || k.TBoxHash == "" {
		return ReportKey{}, fmt.Errorf("%w: report key needs workspace, sha, pack hash and tbox hash: %+v", ErrOntologyInvalid, k)
	}
	return k, nil
}

// String gives the key as one stable text.
func (k ReportKey) String() string {
	return k.Workspace + "@" + k.SHA + "#" + k.PackHash + "#" + k.TBoxHash
}
