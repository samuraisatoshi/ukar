package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func TestOntologyClosedLoop_SpockTrace(t *testing.T) {
	spockBin, err := exec.LookPath("spock")
	if err != nil {
		spockBin = "/Users/alice/.cargo/bin/spock"
		if _, statErr := exec.Command(spockBin, "--version").Output(); statErr != nil {
			t.Skip("spock binary unavailable; skipping trace validation")
		}
	}

	tbox, err := ontology.LoadDomainTBox()
	if err != nil {
		t.Fatalf("load tbox: %v", err)
	}
	repo := newFakeOntoRepo()
	svc := ontoapp.NewService(repo, repo, tbox)
	adapter := newDomainMapOntologyAdapter(svc, nil, nil, nil, nil)
	ctx := context.Background()
	ws := "ws1"
	ruleID := "BR-TRACE-1"
	symFQN := "pkg/order.Apply"
	testEnt := domainmap.CodeEntity{
		FQN:         "pkg/order.TestApply",
		Kind:        domainmap.EntityKindFunc,
		Name:        "TestApply",
		File:        "pkg/order/order_test.go",
		Line:        10,
		ContentHash: "test-h1",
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

	hashID := func(h string) int {
		if h == "hash-v1" {
			return 1
		}
		return 0
	}
	edgeStatusName := func() string {
		edges, _ := repo.ListEdges(ctx, ws, ontodomain.EdgeFilter{
			FromKind: ontodomain.EndpointOntology, FromID: ruleID,
			ToKind: ontodomain.EndpointCodeEntity, ToID: symFQN,
			Kind: ontodomain.RelEnforcedBy,
		})
		if len(edges) == 0 {
			return "Absent"
		}
		switch edges[0].Status {
		case ontodomain.StatusPlanned:
			return "Planned"
		case ontodomain.StatusImplemented:
			return "Implemented"
		case ontodomain.StatusVerified:
			return "Verified"
		case ontodomain.StatusDrifted:
			return "Drifted"
		default:
			return "Absent"
		}
	}
	edgeHashNum := func() int {
		edges, _ := repo.ListEdges(ctx, ws, ontodomain.EdgeFilter{
			FromKind: ontodomain.EndpointOntology, FromID: ruleID,
			ToKind: ontodomain.EndpointCodeEntity, ToID: symFQN,
			Kind: ontodomain.RelEnforcedBy,
		})
		if len(edges) == 0 {
			return 0
		}
		return hashID(edges[0].TargetHash)
	}
	snapshot := func(symHash string, cardStatus string) map[string]any {
		return map[string]any{
			"sym_hash[s1]":           hashID(symHash),
			"edge_status[(r1, s1)]":  edgeStatusName(),
			"edge_hash[(r1, s1)]":    edgeHashNum(),
			"card_status[c1]":        cardStatus,
		}
	}

	// 1. init
	emit(map[string]any{"state": snapshot("hash-v0", "Backlog")})

	// 2. plan_binding
	adapter.ensureNode(ctx, ws, ruleID, ontodomain.NodeBusinessRule, "Order rule", "", ontodomain.StatusPlanned, "kanban", nil)
	adapter.linkEdge(ctx, ws, ontodomain.EndpointOntology, ruleID, ontodomain.EndpointCodeEntity, symFQN, ontodomain.RelEnforcedBy, ontodomain.StatusPlanned, ontodomain.ProvenanceAuthored, "CD-1", "hash-v0")
	emit(map[string]any{"action": "plan_binding", "args": []string{"c1", "r1", "s1"}, "state": snapshot("hash-v0", "Backlog")})

	// 3. start_card
	emit(map[string]any{"action": "start_card", "args": []string{"c1"}, "state": snapshot("hash-v0", "Doing")})

	// 4. analyze_bind (hash-v0 -> Implemented)
	_ = adapter.RecordCodeTagBinding(ctx, ws, domainmap.OntologyTag{
		Kind: domainmap.TagRule, ID: ruleID, EntityFQN: symFQN, File: "pkg/order/order.go", Line: 5, Evidence: "order.go:5",
	}, "hash-v0")
	emit(map[string]any{"action": "analyze_bind", "args": []string{"r1", "s1"}, "state": snapshot("hash-v0", "Doing")})

	// 5. verify_by_test (matching hash-v0 -> Verified)
	_ = adapter.PromoteTestVerification(ctx, ws, symFQN, "hash-v0", testEnt)
	emit(map[string]any{"action": "verify_by_test", "args": []string{"r1", "s1"}, "state": snapshot("hash-v0", "Doing")})

	// 6. mutate_code (hash-v0 -> hash-v1, stale check downgrades Verified -> Drifted)
	_ = adapter.PromoteTestVerification(ctx, ws, symFQN, "hash-v1", testEnt)
	emit(map[string]any{"action": "mutate_code", "args": []string{"s1"}, "state": snapshot("hash-v1", "Doing")})

	// 7. analyze_bind (re-analyze with hash-v1 -> Implemented)
	_ = adapter.RecordCodeTagBinding(ctx, ws, domainmap.OntologyTag{
		Kind: domainmap.TagRule, ID: ruleID, EntityFQN: symFQN, File: "pkg/order/order.go", Line: 5, Evidence: "order.go:5",
	}, "hash-v1")
	emit(map[string]any{"action": "analyze_bind", "args": []string{"r1", "s1"}, "state": snapshot("hash-v1", "Doing")})

	// 8. verify_by_test (matching hash-v1 -> Verified)
	_ = adapter.PromoteTestVerification(ctx, ws, symFQN, "hash-v1", testEnt)
	emit(map[string]any{"action": "verify_by_test", "args": []string{"r1", "s1"}, "state": snapshot("hash-v1", "Doing")})

	// 9. close_card (Done while Verified and hash matches)
	emit(map[string]any{"action": "close_card", "args": []string{"c1"}, "state": snapshot("hash-v1", "Done")})

	specPath := filepath.Join("..", "..", "spec", "ontology_closed_loop.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model", "--require-all-actions")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
	if !strings.Contains(string(out), "matches") {
		t.Logf("spock trace output: %s", string(out))
	}
}
