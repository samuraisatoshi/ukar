package extplugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

func TestMansMemoryAdapter_AllOpsReuseAndFailOpen(t *testing.T) {
	srv := writeFakeMCPServer(t, `
import json, sys, time
init_count = 0
for line in sys.stdin:
    req = json.loads(line)
    rid = req.get("id")
    m = req.get("method")
    if m == "initialize":
        init_count += 1
        resp = {"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":"2025-03-26","serverInfo":{"name":"mans","version":"0.14.0"}}}
    elif m == "tools/call":
        args = req["params"]["arguments"]
        op = args["op"]
        if args.get("query") == "slow":
            time.sleep(0.4)
        if args.get("workspace") == "other-ws":
            body = {"ok":False,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":op,"correlation_id":args["correlation_id"],"error":"workspace_confinement_denied","code":-9}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"structuredContent":body,"isError":True}}
        elif op == "episode_recall":
            body = {"ok":True,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":op,"correlation_id":args["correlation_id"],"workspace":"mans-live","total":init_count,"episodes":[{"episode_id":1,"topic":"ukar-eval","summary":"avoid force push"}]}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"structuredContent":body,"isError":False}}
        else:
            body = {"ok":True,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":op,"correlation_id":args["correlation_id"],"episode_id":1,"deduplicated":False,"sleep_phase":"done","outcome":args.get("outcome","")}
            resp = {"jsonrpc":"2.0","id":rid,"result":{"structuredContent":body,"isError":False}}
    else:
        resp = {"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"unknown"}}
    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
`)

	ad := NewMansMemoryAdapter(MansMemoryConfig{
		MCPCmd:        srv,
		RecallTimeout: 150 * time.Millisecond,
	})
	defer ad.Close()
	ctx := context.Background()

	// Epistemic violation rejected locally before I/O.
	if _, err := ad.SegmentRecord(ctx, domain.SegmentRecordRequest{
		CorrelationID: "bad-1", IdempotencyKey: "ik-bad", EpistemicGrade: domain.GradeCertifiedRule,
	}); !errors.Is(err, domain.ErrEpistemicCeiling) {
		t.Fatalf("expected ErrEpistemicCeiling, got %v", err)
	}

	// All 4 ops succeed over one persistent stdio session (Total == init_count == 1).
	if _, err := ad.SegmentRecord(ctx, domain.SegmentRecordRequest{
		CorrelationID: "s1", IdempotencyKey: "ik-s1", Topic: "ukar-eval", Kind: "failed_attempt", FailedAttempt: "force push",
	}); err != nil {
		t.Fatalf("SegmentRecord failed: %v", err)
	}
	if _, err := ad.AntigenResolve(ctx, domain.AntigenResolveRequest{
		CorrelationID: "a1", IdempotencyKey: "ik-a1", AntigenID: "AG-1", PositivePatternID: "PP-1", SolutionSummary: "use --force-with-lease",
	}); err != nil {
		t.Fatalf("AntigenResolve failed: %v", err)
	}
	cons, err := ad.EpisodeConsolidate(ctx, domain.EpisodeConsolidateRequest{
		CorrelationID: "c1", IdempotencyKey: "ik-c1", EpisodeID: 1, Outcome: "succeeded", RunSleep: true,
	})
	if err != nil || cons.SleepPhase != "done" {
		t.Fatalf("EpisodeConsolidate failed: %+v err=%v", cons, err)
	}
	rec1, err := ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "r1", Topic: "ukar-eval", Query: "force", MaxHits: 4, MaxBytes: 2048, IncludeAntigens: true,
	})
	if err != nil || !rec1.OK || len(rec1.Episodes) != 1 || rec1.Total != 1 {
		t.Fatalf("first recall failed: %+v err=%v", rec1, err)
	}
	rec2, err := ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "r2", Topic: "ukar-eval", Query: "force", MaxHits: 4, MaxBytes: 2048,
	})
	if err != nil || rec2.Total != 1 {
		t.Fatalf("persistent session should reuse single initialize (Total=1): %+v err=%v", rec2, err)
	}

	// Workspace confinement maps to domain.ErrWorkspaceConfinement.
	if _, err := ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "r-ws", Workspace: "other-ws", Query: "force",
	}); !errors.Is(err, domain.ErrWorkspaceConfinement) {
		t.Fatalf("expected ErrWorkspaceConfinement, got %v", err)
	}

	// Slow call exceeds 150ms recall budget and returns DeadlineExceeded.
	start := time.Now()
	_, err = ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "r-slow", Query: "slow",
	})
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if time.Since(start) > 350*time.Millisecond {
		t.Fatalf("recall timeout did not abort promptly: %v", time.Since(start))
	}
}

func TestMansMemoryAdapter_Plane2UnixSocketBearerSessionAndFailOpen(t *testing.T) {
	const token = "plane2-secret-token-0123456789abcdef"
	const sid = "sess-plane2-001"
	var sawDELETE atomic.Bool
	var sawSIDHeader atomic.Bool
	var forceStatus atomic.Int32

	sock := startUnixHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			sawDELETE.Store(true)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if code := forceStatus.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		if r.Header.Get("Mcp-Session-Id") == sid {
			sawSIDHeader.Store(true)
		}
		var req struct {
			ID     any `json:"id"`
			Params struct {
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Mcp-Session-Id", sid)
		w.Header().Set("Content-Type", "application/json")
		args := req.Params.Arguments
		op, _ := args["op"].(string)
		body := map[string]any{
			"ok":               true,
			"contract_id":      "mans.ukar.memory",
			"contract_version": "1.0",
			"op":               op,
			"correlation_id":   args["correlation_id"],
			"episode_id":       1,
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{"structuredContent": body, "isError": false},
		})
	}))

	ad := NewMansMemoryAdapter(MansMemoryConfig{
		UnixSocket:    sock,
		AuthToken:     token,
		RecallTimeout: 150 * time.Millisecond,
	})
	ctx := context.Background()

	if _, err := ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "u-r1", Workspace: "ukar", Query: "plane2",
	}); err != nil {
		t.Fatalf("EpisodeRecall over AF_UNIX failed: %v", err)
	}
	if _, err := ad.SegmentRecord(ctx, domain.SegmentRecordRequest{
		CorrelationID: "u-s1", IdempotencyKey: "ik-u-s1", Workspace: "ukar", Kind: "lesson", Note: "plane2 ok",
	}); err != nil {
		t.Fatalf("SegmentRecord over AF_UNIX failed: %v", err)
	}
	if !sawSIDHeader.Load() {
		t.Fatal("expected second call to send persisted Mcp-Session-Id header")
	}

	// 401, 405, and 503 all fail open wrapping domain.ErrUnavailable.
	for _, code := range []int32{http.StatusUnauthorized, http.StatusMethodNotAllowed, http.StatusServiceUnavailable} {
		forceStatus.Store(code)
		_, err := ad.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
			CorrelationID: "u-fail", Workspace: "ukar", Query: "plane2",
		})
		if !errors.Is(err, domain.ErrUnavailable) {
			t.Fatalf("status %d: expected ErrUnavailable, got %v", code, err)
		}
	}

	// Close must never send DELETE /mcp against Plane 2.
	if err := ad.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if sawDELETE.Load() {
		t.Fatal("adapter must never send DELETE /mcp against Plane 2")
	}

	// Missing socket fails open with domain.ErrUnavailable.
	missing := NewMansMemoryAdapter(MansMemoryConfig{
		UnixSocket: filepath.Join(t.TempDir(), "does-not-exist.sock"),
		AuthToken:  token,
	})
	if _, err := missing.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID: "u-miss", Workspace: "ukar", Query: "plane2",
	}); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("missing socket: expected ErrUnavailable, got %v", err)
	}
}
