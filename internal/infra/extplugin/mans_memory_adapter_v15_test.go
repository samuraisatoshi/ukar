package extplugin

import (
	"context"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

func TestMansMemoryAdapterV15_PrecheckAndQuarantine(t *testing.T) {
	srv := writeFakeMCPServer(t, `
import json, sys
for line in sys.stdin:
    req = json.loads(line)
    rid = req.get("id")
    m = req.get("method")
    if m == "initialize":
        resp = {"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"mans","version":"0.15.0"}}}
    elif m == "tools/call":
        name = req["params"]["name"]
        args = req["params"]["arguments"]
        if name == "mans_precheck":
            body = {"ok":True,"verdict":"BLOCK","risk_bp":8200,"uncertainty_q":1200,"jepa_loaded":1,"antigens":[{"id":"ag-1","summary":"corrupt WAL tail"}]}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"content":[{"type":"text","text":json.dumps(body)}]}}
        elif name == "mans_quarantine_review":
            op = args["op"]
            if op == "list":
                body = {"ok":True,"op":"list","claims":[{"claim_id":7,"subject":"wal-replay","payload":"hypothesis"}]}
            elif op == "promote":
                body = {"ok":True,"op":"promote","claim_id":args["claim_id"],"promoted":True,"epistemic_grade":"OBSERVED_FACT"}
            else:
                body = {"ok":True,"op":"reject","claim_id":args["claim_id"],"rejected":True}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"content":[{"type":"text","text":json.dumps(body)}]}}
        else:
            resp = {"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"unknown tool"}}
    else:
        resp = {"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"unknown"}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`)
	ad := NewMansMemoryAdapter(MansMemoryConfig{MCPCmd: srv, RecallTimeout: 2 * time.Second})
	defer ad.Close()
	ctx := context.Background()

	pc, err := ad.Precheck(ctx, domain.PrecheckRequest{Workspace: "ukar", Topic: "wal-replay", Action: "truncate WAL"})
	if err != nil || pc.Verdict != "BLOCK" || pc.RiskBP != 8200 || pc.JEPALoaded != 1 || pc.Source != "mans_precheck" {
		t.Fatalf("unexpected precheck result: %+v err=%v", pc, err)
	}

	listed, err := ad.QuarantineReview(ctx, domain.QuarantineReviewRequest{Workspace: "ukar", Op: "list"})
	if err != nil || len(listed.Claims) != 1 || listed.Claims[0].ClaimID != 7 {
		t.Fatalf("unexpected quarantine list: %+v err=%v", listed, err)
	}
	prom, err := ad.QuarantineReview(ctx, domain.QuarantineReviewRequest{Workspace: "ukar", Op: "promote", ClaimID: 7})
	if err != nil || !prom.Promoted || prom.EpistemicGrade != "OBSERVED_FACT" {
		t.Fatalf("unexpected quarantine promote: %+v err=%v", prom, err)
	}
	rej, err := ad.QuarantineReview(ctx, domain.QuarantineReviewRequest{Workspace: "ukar", Op: "reject", ClaimID: 7})
	if err != nil || !rej.Rejected {
		t.Fatalf("unexpected quarantine reject: %+v err=%v", rej, err)
	}
}

func TestMansMemoryAdapterV15_PrecheckRecallFallbackOnPlane2(t *testing.T) {
	srv := writeFakeMCPServer(t, `
import json, sys
for line in sys.stdin:
    req = json.loads(line)
    rid = req.get("id")
    m = req.get("method")
    if m == "initialize":
        resp = {"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"mans","version":"0.14.0"}}}
    elif m == "tools/call":
        name = req["params"]["name"]
        if name == "mans_precheck":
            resp = {"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"unknown tool: mans_precheck disabled in plane 2"}}
        else:
            body = {"ok":True,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":"episode_recall","correlation_id":"c","lymphatic_markers":[{"id":"ag-9","kind":"UNRESOLVED_ANTIGEN","summary":"avoid retired model"},{"id":"pp-1","kind":"POSITIVE_PATTERN","summary":"batch embed"}],"total":2}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"content":[{"type":"text","text":json.dumps(body)}]}}
    else:
        resp = {"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"unknown"}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`)
	ad := NewMansMemoryAdapter(MansMemoryConfig{MCPCmd: srv, RecallTimeout: 2 * time.Second})
	defer ad.Close()

	pc, err := ad.Precheck(context.Background(), domain.PrecheckRequest{Workspace: "ukar", Topic: "gemini-embed", Action: "embed chunks"})
	if err != nil || pc.Source != "recall_fallback" || pc.Verdict != "CAUTION" || pc.RiskBP != 5500 || len(pc.Antigens) != 1 || pc.Antigens[0].ID != "ag-9" {
		t.Fatalf("unexpected fallback precheck result: %+v err=%v", pc, err)
	}
}
