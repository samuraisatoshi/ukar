package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type traceGraphReader struct{}

func (traceGraphReader) ExpandNeighbors(_ context.Context, _ string, _ []string, maxHops int) ([]domrag.EvidenceNode, []domrag.EvidenceEdge, error) {
	nodes := []domrag.EvidenceNode{
		{ID: "n2", Namespace: "ontology", Content: "rule", TokenCount: 2, Hop: 2, Score: 0.7, Provenance: domrag.ProvenanceVerified},
		{ID: "n3", Namespace: "ontology", Content: "dropped", TokenCount: 4, Hop: 3, Score: 0.5, Provenance: domrag.ProvenanceInferred},
	}
	var out []domrag.EvidenceNode
	for _, n := range nodes {
		if n.Hop <= maxHops {
			out = append(out, n)
		}
	}
	return out, []domrag.EvidenceEdge{
		{FromID: "n1", ToID: "n2", Relation: "enforced_by"},
		{FromID: "n2", ToID: "n3", Relation: "supports"},
	}, nil
}

func TestGraphRAGExpansion_SpockTrace(t *testing.T) {
	spockBin, err := exec.LookPath("spock")
	if err != nil {
		spockBin = "/Users/alice/.cargo/bin/spock"
		if _, statErr := exec.Command(spockBin, "--version").Output(); statErr != nil {
			t.Skip("spock binary unavailable; skipping trace validation")
		}
	}

	exp := ragapp.NewGraphExpansionService(traceGraphReader{})
	seeds := []domrag.EvidenceNode{
		{ID: "n1", Namespace: "code", Content: "func", TokenCount: 2, Hop: 0, Score: 0.9, Provenance: domrag.ProvenanceVerified},
	}
	sg, err := exp.Expand(context.Background(), "ws1", "rule", seeds, 2, 6)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}

	var trace bytes.Buffer
	emit := func(ev map[string]any) {
		b, merr := json.Marshal(ev)
		if merr != nil {
			t.Fatalf("marshal trace event: %v", merr)
		}
		trace.Write(b)
		trace.WriteByte('\n')
	}
	clone := func(s []string) []string {
		cp := slices.Clone(s)
		if cp == nil {
			return []string{}
		}
		return cp
	}

	seen := []string{}
	packed := []string{}
	endpoints := []string{}
	maxHop := 0
	tokens := 0
	phase := 0
	snap := func() map[string]any {
		return map[string]any{
			"phase": phase, "seen": clone(seen), "packed": clone(packed),
			"max_hop_seen": maxHop, "packed_tokens": tokens, "edge_endpoints": clone(endpoints),
		}
	}
	addUnique := func(dst []string, v string) []string {
		if !slices.Contains(dst, v) {
			return append(dst, v)
		}
		return dst
	}

	emit(map[string]any{"state": snap()})
	for _, s := range seeds {
		seen = addUnique(seen, s.ID)
		emit(map[string]any{"action": "add_seed", "args": []string{s.ID}, "state": snap()})
	}
	for _, n := range sg.Nodes {
		if n.Hop > 0 {
			phase = 1
			seen = addUnique(seen, n.ID)
			if n.Hop > maxHop {
				maxHop = n.Hop
			}
			emit(map[string]any{"action": "expand_hop", "args": []any{n.ID, n.Hop}, "state": snap()})
		}
	}
	for _, n := range sg.Nodes {
		phase = 2
		packed = addUnique(packed, n.ID)
		tokens += n.TokenCount
		emit(map[string]any{"action": "pack_node", "args": []any{n.ID, n.TokenCount}, "state": snap()})
	}
	for _, e := range sg.Edges {
		phase = 3
		endpoints = addUnique(endpoints, e.FromID)
		endpoints = addUnique(endpoints, e.ToID)
		emit(map[string]any{"action": "emit_edge", "args": []string{e.FromID, e.ToID}, "state": snap()})
	}
	phase = 4
	emit(map[string]any{"action": "finish", "args": []any{}, "state": snap()})

	specPath := filepath.Join("..", "..", "spec", "graphrag_expansion.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model", "--require-all-actions")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
}
