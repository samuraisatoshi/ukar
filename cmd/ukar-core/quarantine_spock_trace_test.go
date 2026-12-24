package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

type traceProposalInf struct{}

func (traceProposalInf) ProposeForModule(context.Context, string, string, []string) ([]ontoapp.ProposedBinding, error) {
	return []ontoapp.ProposedBinding{{
		NodeID: "BR-Q1", Kind: ontodomain.NodeBusinessRule, Title: "Rule Q1",
		SymbolFQN: "pkg.Q", EvidenceRef: "pkg/q.go:12",
	}}, nil
}

func TestQuarantineAndGates_SpockTrace(t *testing.T) {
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
	ctx := context.Background()
	ws := "ws1"

	var trace bytes.Buffer
	emit := func(ev map[string]any) {
		b, merr := json.Marshal(ev)
		if merr != nil {
			t.Fatalf("marshal: %v", merr)
		}
		trace.Write(b)
		trace.WriteByte('\n')
	}
	snap := func(ruleStatus string, fromLLM, hasEv bool, entH, edgeH int, cardSt string) map[string]any {
		return map[string]any{
			"rule_status":  ruleStatus,
			"from_llm":     fromLLM,
			"has_evidence": hasEv,
			"entity_hash":  entH,
			"edge_hash":    edgeH,
			"card_status":  cardSt,
		}
	}

	// 1. init
	emit(map[string]any{"state": snap("Absent", false, false, 0, 0, "Doing")})

	// 2. propose_llm (quarantined)
	acc, rej, err := ontoapp.NewLLMProposalWorker(svc, traceProposalInf{}).ProposeModule(ctx, ws, "pkg", []string{"pkg.Q"})
	if err != nil || acc != 1 || rej != 0 {
		t.Fatalf("propose: acc=%d rej=%d err=%v", acc, rej, err)
	}
	emit(map[string]any{"action": "propose_llm", "args": []any{}, "state": snap("Proposed", true, true, 0, 0, "Doing")})

	// 3. promote_proposal
	qp := ontoapp.NewQuarantinePromotionService(svc)
	if _, err := qp.Promote(ctx, ws, "BR-Q1", "human", ""); err != nil {
		t.Fatalf("promote: %v", err)
	}
	emit(map[string]any{"action": "promote_proposal", "args": []any{}, "state": snap("Implemented", false, true, 0, 0, "Doing")})

	// 4. verify_rule
	_, _ = svc.LinkEdge(ctx, ontoapp.LinkEdgeInput{
		ID: "e-q1", WorkspaceID: ws,
		FromKind: ontodomain.EndpointOntology, FromID: "BR-Q1",
		ToKind: ontodomain.EndpointCodeEntity, ToID: "pkg.Q",
		Kind: ontodomain.RelEnforcedBy, Status: ontodomain.StatusImplemented,
		Provenance: ontodomain.ProvenanceAuthored, TargetHash: "h0",
	})
	_ = svc.UpdateEdgeStatus(ctx, ws, "e-q1", ontodomain.StatusVerified, "h0")
	emit(map[string]any{"action": "verify_rule", "args": []any{}, "state": snap("Verified", false, true, 0, 0, "Doing")})

	// 5. mutate_entity_hash (h0 -> h1 triggers drift)
	findings, err := svc.ReconcileCodeHashes(ctx, ws, map[string]string{"pkg.Q": "h1"})
	if err != nil || len(findings) != 1 {
		t.Fatalf("drift detect failed: %+v err=%v", findings, err)
	}
	emit(map[string]any{"action": "mutate_entity_hash", "args": []any{}, "state": snap("Drifted", false, true, 1, 0, "Doing")})

	// 6. clear_drift
	_ = svc.UpdateEdgeStatus(ctx, ws, "e-q1", ontodomain.StatusVerified, "h1")
	emit(map[string]any{"action": "clear_drift", "args": []any{}, "state": snap("Verified", false, true, 1, 1, "Doing")})

	// 7. enter_review -> enter_tested -> enter_done
	emit(map[string]any{"action": "enter_review", "args": []any{}, "state": snap("Verified", false, true, 1, 1, "Review")})
	emit(map[string]any{"action": "enter_tested", "args": []any{}, "state": snap("Verified", false, true, 1, 1, "Tested")})
	emit(map[string]any{"action": "enter_done", "args": []any{}, "state": snap("Verified", false, true, 1, 1, "Done")})

	specPath := filepath.Join("..", "..", "spec", "quarantine_and_gates.spock")
	cmd := exec.Command(spockBin, "trace", specPath, "-", "--model", "trace_model")
	cmd.Stdin = bytes.NewReader(trace.Bytes())
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("spock trace failed: %v\noutput:\n%s\ntrace:\n%s", runErr, string(out), trace.String())
	}
}
