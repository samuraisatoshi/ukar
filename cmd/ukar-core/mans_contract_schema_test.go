package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// Exact root key set from MANS mans_ukar_memory_v1.schema.json / mans_bridge_ukar_memory.c.
var mansSchemaRootKeys = map[string]bool{
	"cmd": true, "contract_id": true, "contract_version": true, "correlation_id": true,
	"idempotency_key": true, "actor": true, "op": true, "workspace": true, "consult": true,
	"epistemic_grade": true, "provenance": true, "topic": true, "sprint_id": true,
	"card_id": true, "query": true, "max_hits": true, "max_bytes": true,
	"include_antigens": true, "include_resident": true, "kind": true, "note": true,
	"problem": true, "failed_attempt": true, "working_solution": true, "lesson": true,
	"outcome": true, "duration_sec": true, "episode_id": true, "recipe": true,
	"run_sleep": true, "max_resident_bytes": true, "antigen_id": true,
	"positive_pattern_id": true, "specialty": true, "solution_summary": true,
}

var mansSchemaKinds = map[string]bool{
	"decision": true, "lesson": true, "problem": true,
	"failed_attempt": true, "working_solution": true, "result": true,
}

func assertStrictMansV1Request(t *testing.T, args map[string]any) {
	t.Helper()
	for k := range args {
		if !mansSchemaRootKeys[k] {
			t.Fatalf("unexpected root key %q not in mans_ukar_memory_v1 schema: %+v", k, args)
		}
	}
	if args["contract_id"] != "mans.ukar.memory" || args["contract_version"] != "1.0" || args["actor"] != "ukar" {
		t.Fatalf("invalid contract envelope: %+v", args)
	}
	op, _ := args["op"].(string)
	isMutation := op != "episode_recall"
	if isMutation {
		if ik, _ := args["idempotency_key"].(string); strings.TrimSpace(ik) == "" {
			t.Fatalf("mutation %q missing idempotency_key", op)
		}
		if c, ok := args["consult"]; ok && c != nil {
			t.Fatalf("mutation %q must not send consult", op)
		}
	}
	if grade, ok := args["epistemic_grade"].(string); ok && grade != "" {
		if grade == "CERTIFIED_RULE" {
			t.Fatalf("actor ukar must never submit CERTIFIED_RULE")
		}
		if grade == "QUARANTINED" && op != "segment_record" {
			t.Fatalf("QUARANTINED allowed only on segment_record, got %q", op)
		}
	}
	if op == "segment_record" {
		if kind, ok := args["kind"].(string); ok && kind != "" && !mansSchemaKinds[kind] {
			t.Fatalf("invalid segment_record kind %q not in MANS C11 valid_kind enum", kind)
		}
	}
	if op == "episode_consolidate" {
		if outcome, _ := args["outcome"].(string); outcome != "succeeded" && outcome != "failed" && outcome != "revised" {
			t.Fatalf("invalid episode_consolidate outcome %q", outcome)
		}
	}
}

func TestMansContractSchema_AllRuntimePayloadsStrict(t *testing.T) {
	var mu sync.Mutex
	var recorded []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		args, _ := rpc.Params["arguments"].(map[string]any)
		mu.Lock()
		recorded = append(recorded, args)
		mu.Unlock()
		op, _ := args["op"].(string)
		var body string
		if op == "episode_recall" {
			body = `{"ok":true,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":"episode_recall","correlation_id":"c1","workspace":"ukar","episodes":[{"episode_id":7,"topic":"gemini-embed","outcome":"succeeded","recipe":"batch","note":"use batchEmbedContents"}],"anti_patterns":[],"lymphatic_markers":[{"id":"ag-1","specialty":"gemini-embed","kind":"UNRESOLVED_ANTIGEN","summary":"avoid retired text-embedding-004"},{"id":"pp-1","specialty":"pg-migrations","kind":"POSITIVE_PATTERN","summary":"always run ukar-migrate first"}],"resident_block":"keep topics canonical","peer_consultations":[{"workspace":"parabok","episode_id":3,"topic":"pareto","summary":"label measured metrics"}],"total":3}`
		} else {
			body = `{"ok":true,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":"` + op + `","correlation_id":"c1","episode_id":7}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": body}},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("UKAR_EPISODIC_MEMORY_PLUGIN", "mans")
	t.Setenv("UKAR_MANS_MCP_CMD", "")
	t.Setenv("UKAR_MANS_UNIX_SOCK", "")
	t.Setenv("UKAR_MANS_HTTP_URL", srv.URL)
	rt := buildMansRuntime(nil)
	if rt == nil {
		t.Fatal("expected mansRuntime")
	}

	items, err := rt.LoadEpisodicPackItems(context.Background(), "ukar", "gemini embed", 1000)
	if err != nil {
		t.Fatalf("LoadEpisodicPackItems failed: %v", err)
	}
	var sawAntigen, sawPositive, sawPeer bool
	for _, it := range items {
		switch it.ID {
		case "mans:antigen:ag-1":
			sawAntigen = it.Category == "episodic_antipattern" && strings.Contains(it.Content, "text-embedding-004")
		case "mans:pattern:pp-1":
			sawPositive = it.Category == "episodic_lesson" && strings.Contains(it.Content, "ukar-migrate")
		}
		if strings.HasPrefix(it.ID, "mans:peer:parabok:") {
			sawPeer = it.Category == "episodic_peer" && strings.Contains(it.Content, "measured metrics")
		}
	}
	if !sawAntigen || !sawPositive || !sawPeer {
		t.Fatalf("unexpected recall mapping: antigen=%v positive=%v peer=%v items=%+v", sawAntigen, sawPositive, sawPeer, items)
	}

	rt.EnqueueFailedAttempt(ctxdomain.AttemptRecordResult{
		Attempt: ctxdomain.FailedAttempt{
			ID: "fa-s1", WorkspaceID: "ukar", CardID: "CD-99",
			Approach: "gemini embed sequential", ErrorSummary: "429 timeout", ErrorFingerprint: "fp1",
		},
	})
	rt.EnqueueCardDone("ukar", kanban.Card{ID: "CD-99", SprintID: "SP-1", Title: "Fix gemini batch"})
	rt.EnqueueKBEntry(kbdomain.KBEntry{ID: "KB-1", WorkspaceID: "ukar", Problem: "dim mismatch", Solution: "use 768"})
	rt.EnqueueSessionFinish(ctxdomain.Session{ID: "sess-1", WorkspaceID: "ukar", Purpose: "gemini", Summary: "done"})
	rt.EnqueueSprintClose("ukar", kanban.Sprint{ID: "SP-1", Name: "Sprint 1", Goal: "mans"})
	_ = rt.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(recorded) < 6 {
		t.Fatalf("expected >= 6 calls, got %d", len(recorded))
	}
	for i, args := range recorded {
		assertStrictMansV1Request(t, args)
		if args["op"] == "segment_record" && args["kind"] == "kb_lesson" {
			t.Fatalf("call[%d] must never send invalid kind kb_lesson", i)
		}
	}
}

func TestLymphaticMarker_RealC11Unmarshal(t *testing.T) {
	raw := `{"ok":true,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":"episode_recall","correlation_id":"r1","lymphatic_markers":[{"id":"ag-9","specialty":"wal-replay","kind":"UNRESOLVED_ANTIGEN","summary":"corrupt CRC tail"},{"id":"pp-9","specialty":"wal-replay","kind":"POSITIVE_PATTERN","summary":"skip corrupt tail"}],"peer_consultations":[{"workspace":"peer-a","episode_id":12,"topic":"wal","summary":"fsync parent dir"}],"total":2}`
	var resp domainext.EpisodeRecallResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(resp.LymphaticMarkers) != 2 || resp.LymphaticMarkers[0].Summary != "corrupt CRC tail" || resp.LymphaticMarkers[1].Kind != "POSITIVE_PATTERN" {
		t.Fatalf("unexpected markers: %+v", resp.LymphaticMarkers)
	}
	if len(resp.PeerConsultations) != 1 || resp.PeerConsultations[0].Workspace != "peer-a" || resp.PeerConsultations[0].Summary != "fsync parent dir" {
		t.Fatalf("unexpected peer_consultations: %+v", resp.PeerConsultations)
	}
}

func TestMansContractSchema_SwarmAndGateHooksAndCanonicalTopics(t *testing.T) {
	var mu sync.Mutex
	var recorded []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		args, _ := rpc.Params["arguments"].(map[string]any)
		mu.Lock()
		recorded = append(recorded, args)
		mu.Unlock()
		op, _ := args["op"].(string)
		body := `{"ok":true,"contract_id":"mans.ukar.memory","contract_version":"1.0","op":"` + op + `","correlation_id":"c1","episode_id":9}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result":  map[string]any{"content": []map[string]any{{"type": "text", "text": body}}},
		})
	}))
	defer srv.Close()

	t.Setenv("UKAR_EPISODIC_MEMORY_PLUGIN", "mans")
	t.Setenv("UKAR_MANS_MCP_CMD", "")
	t.Setenv("UKAR_MANS_UNIX_SOCK", "")
	t.Setenv("UKAR_MANS_HTTP_URL", srv.URL)
	rt := buildMansRuntime(nil)
	if rt == nil {
		t.Fatal("expected mansRuntime")
	}

	rt.EnqueueSwarmFail("ukar", "run-1", "w-1", "CD-42", "missing pgvector index", 18)
	rt.EnqueueSwarmComplete("ukar", "run-1", "w-2", "CD-42", 42)
	rt.EnqueueTaskValidate("ukar", "CT-42-1", "CD-42", "pgvector-index", false, "query plan uses seq scan", 12)
	rt.EnqueueTaskValidate("ukar", "CT-42-1", "CD-42", "pgvector-index", true, "uses hnsw index", 15)
	rt.EnqueuePatchVerdict("ukar", kanban.StackVerdict{ID: "vd-1", CardID: "CD-42", CommitSHA: "abc123", PatchID: "p-1", Verdict: kanban.VerdictIssues, LiveProof: "race detected in swarm"})
	rt.EnqueuePatchVerdict("ukar", kanban.StackVerdict{ID: "vd-2", CardID: "CD-42", CommitSHA: "def456", PatchID: "p-2", Verdict: kanban.VerdictPass, LiveProof: "go test -race clean"})
	_ = rt.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(recorded) < 6 {
		t.Fatalf("expected >= 6 calls, got %d", len(recorded))
	}
	sawQuarantined := false
	for i, args := range recorded {
		assertStrictMansV1Request(t, args)
		if topic, ok := args["topic"].(string); ok {
			if strings.HasPrefix(strings.ToLower(topic), "cd-") || strings.HasPrefix(strings.ToLower(topic), "kb-") {
				t.Fatalf("call[%d] used raw ephemeral ID as topic: %q", i, topic)
			}
		}
		if args["epistemic_grade"] == "QUARANTINED" {
			sawQuarantined = true
		}
	}
	if !sawQuarantined {
		t.Fatal("expected EnqueueSwarmComplete to stage QUARANTINED claim")
	}
}
