package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	infraext "github.com/samuraisatoshi/ukar/internal/infra/extplugin"
)

type fakeCardLister struct {
	cards []kanban.Card
}

func (f fakeCardLister) ListCards(_ context.Context, filter kanban.CardFilter) ([]kanban.Card, error) {
	var out []kanban.Card
	for _, c := range f.cards {
		if filter.Status == "" || c.Status == filter.Status {
			out = append(out, c)
		}
	}
	return out, nil
}

func TestMansGovernance_PrecompactAndReanchorSafeguards(t *testing.T) {
	var mu sync.Mutex
	var recorded []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			ID     any            `json:"id"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		args, _ := rpc.Params["arguments"].(map[string]any)
		mu.Lock()
		recorded = append(recorded, args)
		mu.Unlock()

		op, _ := args["op"].(string)
		body := map[string]any{
			"ok":               true,
			"contract_id":      "mans.ukar.memory",
			"contract_version": "1.0",
			"op":               op,
			"correlation_id":   args["correlation_id"],
		}
		if op == "segment_record" {
			body["episode_id"] = 42
		}
		if op == "episode_recall" {
			if topic, _ := args["topic"].(string); strings.HasPrefix(topic, "checkpoint/") {
				body["episodes"] = []map[string]any{
					{
						"episode_id": 42,
						"topic":      topic,
						"note":       "[2027-01-01T15:00:00Z] status=paused | investigation=checked hook path",
					},
				}
			} else {
				body["lymphatic_markers"] = []map[string]any{
					{"id": "ag-gov-1", "status": "open", "kind": "UNRESOLVED_ANTIGEN", "summary": "Avoid native Read on managed files"},
				}
				body["resident_block"] = "Keep Go files <= 540 LOC."
			}
		}
		raw, _ := json.Marshal(body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(raw)}},
			},
		})
	}))
	defer srv.Close()

	rt := newMansRuntime(infraext.NewMansMemoryAdapter(infraext.MansMemoryConfig{
		HTTPURL:       srv.URL,
		RecallTimeout: 500 * time.Millisecond,
	}), nil)
	fixedNow := time.Date(2027, 1, 1, 15, 0, 0, 0, time.UTC)
	mux := http.NewServeMux()
	registerMansGovernanceEndpoints(mansGovDeps{
		mans: rt,
		cards: fakeCardLister{cards: []kanban.Card{
			{ID: "CD-45", Title: "Guard compaction", Status: kanban.StatusDoing},
			{ID: "CD-99", Title: "Done card", Status: kanban.StatusDone},
		}},
		workspaceID: "ukar",
		now:         func() time.Time { return fixedNow },
	}, mux)

	post := func(path string, payload map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", path, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return out
	}

	// Rule #3: empty precompact flush must skip MANS completely.
	empty := post("/tools/episodic.precompact-flush", map[string]any{
		"workspace_id": "ukar",
		"session_id":   "sess-1",
		"card_id":      "CD-45",
	})
	if empty["skipped"] != true {
		t.Fatalf("expected empty precompact to be skipped: %+v", empty)
	}

	// Real precompact flush with durable knowledge.
	flushed := post("/tools/episodic.precompact-flush", map[string]any{
		"workspace_id":          "ukar",
		"session_id":            "sess-1",
		"card_id":               "CD-45",
		"decisions":             []string{"Keep live card state in Kanban"},
		"discarded_hypotheses":  []string{"Store card column in MANS"},
		"investigation_summary": "Verified hook timeout path",
	})
	if flushed["checkpoint_topic"] != "checkpoint/cd-45" {
		t.Fatalf("unexpected checkpoint_topic: %+v", flushed)
	}

	// Duplicate unchanged flush must be deduplicated (Rule #3).
	dup := post("/tools/episodic.precompact-flush", map[string]any{
		"workspace_id":          "ukar",
		"session_id":            "sess-1",
		"card_id":               "CD-45",
		"decisions":             []string{"Keep live card state in Kanban"},
		"discarded_hypotheses":  []string{"Store card column in MANS"},
		"investigation_summary": "Verified hook timeout path",
	})
	if dup["deduplicated"] != true {
		t.Fatalf("expected duplicate flush to be deduplicated: %+v", dup)
	}

	// Governance violation records once and deduplicates repeat in same session.
	gv1 := post("/tools/episodic.governance-violation", map[string]any{
		"workspace_id": "ukar",
		"session_id":   "sess-1",
		"card_id":      "CD-45",
		"policy_id":    "redirect-native-read",
		"gate_type":    "guardrails",
		"tool_name":    "Read",
		"summary":      "Use file_read instead of native Read",
	})
	if gv1["recorded"] != true || gv1["topic"] != "governance-tool-routing" {
		t.Fatalf("unexpected governance violation response: %+v", gv1)
	}
	gv2 := post("/tools/episodic.governance-violation", map[string]any{
		"workspace_id": "ukar",
		"session_id":   "sess-1",
		"card_id":      "CD-45",
		"policy_id":    "redirect-native-read",
		"gate_type":    "guardrails",
		"tool_name":    "Read",
		"summary":      "Use file_read instead of native Read",
	})
	if gv2["deduplicated"] != true {
		t.Fatalf("expected repeat governance violation to deduplicate: %+v", gv2)
	}

	// Wait for async FIFO worker to flush all segment_record calls.
	rt.Close()

	// Build a second runtime against the same server for synchronous reanchor-brief recall.
	rt2 := newMansRuntime(infraext.NewMansMemoryAdapter(infraext.MansMemoryConfig{
		HTTPURL:       srv.URL,
		RecallTimeout: 500 * time.Millisecond,
	}), nil)
	defer rt2.Close()
	mux2 := http.NewServeMux()
	registerMansGovernanceEndpoints(mansGovDeps{
		mans:        rt2,
		cards:       fakeCardLister{cards: []kanban.Card{{ID: "CD-45", Title: "Guard compaction", Status: kanban.StatusDoing}}},
		workspaceID: "ukar",
	}, mux2)
	req := httptest.NewRequest(http.MethodPost, "/tools/episodic.reanchor-brief", bytes.NewReader([]byte(`{"workspace_id":"ukar","session_id":"sess-1","card_id":"CD-45"}`)))
	rec := httptest.NewRecorder()
	mux2.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reanchor-brief returned %d: %s", rec.Code, rec.Body.String())
	}
	var brief map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &brief); err != nil {
		t.Fatalf("decode reanchor-brief: %v", err)
	}
	if !strings.Contains(brief["kanban_rule"].(string), "kanban_card-get") {
		t.Fatalf("missing kanban_rule guidance: %+v", brief)
	}
	if !strings.Contains(brief["latest_checkpoint"].(string), "status=paused") {
		t.Fatalf("missing latest_checkpoint: %+v", brief)
	}
	if len(brief["live_cards"].([]any)) != 1 {
		t.Fatalf("expected 1 live doing card, got: %+v", brief["live_cards"])
	}

	// Inspect every MANS payload recorded.
	mu.Lock()
	defer mu.Unlock()
	var sawCheckpointWrite, sawCheckpointRecall bool
	for _, args := range recorded {
		if _, isPrecheck := args["action"]; isPrecheck {
			if _, hasMode := args["mode"]; hasMode {
				t.Fatalf("Rule #4 violated: mode key must never be sent: %+v", args)
			}
			continue
		}
		assertStrictMansV1Request(t, args)
		if _, hasMode := args["mode"]; hasMode {
			t.Fatalf("Rule #4 violated: mode key must never be sent: %+v", args)
		}
		if args["outcome"] == "open" {
			t.Fatalf("Rule #3 violated: outcome=open must never be sent: %+v", args)
		}
		op, _ := args["op"].(string)
		topic, _ := args["topic"].(string)
		if op == "segment_record" && topic == "checkpoint/cd-45" {
			sawCheckpointWrite = true
			if note, _ := args["note"].(string); !strings.Contains(note, "2027-01-01T15:00:00Z") {
				t.Fatalf("Rule #2 violated: checkpoint note missing RFC3339 timestamp: %q", note)
			}
		}
		if op == "episode_recall" && topic == "checkpoint/cd-45" {
			sawCheckpointRecall = true
			if q, _ := args["query"].(string); q != "" {
				t.Fatalf("Rule #2 violated: checkpoint recall query must be empty, got %q", q)
			}
			if mh, _ := args["max_hits"].(float64); mh != 1 {
				t.Fatalf("Rule #2 violated: checkpoint recall max_hits must be 1, got %v", mh)
			}
		}
	}
	if !sawCheckpointWrite || !sawCheckpointRecall {
		t.Fatalf("expected checkpoint write (%v) and recall (%v)", sawCheckpointWrite, sawCheckpointRecall)
	}
}

func TestMansGovernance_DisabledFailOpen(t *testing.T) {
	mux := http.NewServeMux()
	registerMansGovernanceEndpoints(mansGovDeps{
		cards:       fakeCardLister{cards: []kanban.Card{{ID: "CD-1", Title: "Active", Status: kanban.StatusDoing}}},
		workspaceID: "ukar",
	}, mux)
	for _, path := range []string{
		"/tools/episodic.precompact-flush",
		"/tools/episodic.governance-violation",
		"/tools/episodic.reanchor-brief",
	} {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(`{"workspace_id":"ukar","policy_id":"x","summary":"s"}`)))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s with nil mans returned %d", path, rec.Code)
		}
	}
}

func TestGovernanceTopicAndCheckpointTopic(t *testing.T) {
	if got := checkpointTopic("CD-MANS-COMPACT-REANCHOR-01", "sess-1"); got != "checkpoint/cd-mans-compact-reanchor-01" {
		t.Fatalf("unexpected checkpointTopic: %q", got)
	}
	if got := checkpointTopic("", "sess/abc:123"); !strings.HasPrefix(got, "checkpoint/") || len(got) > 63 {
		t.Fatalf("unexpected session checkpointTopic: %q", got)
	}
	if got := governanceTopic("file-loc-cap", "archtest"); got != "design-file-loc-cap" {
		t.Fatalf("unexpected governanceTopic: %q", got)
	}
	if got := governanceTopic("review-gate", "kanban-gate"); got != "design-hexagonal-layers" {
		t.Fatalf("unexpected governanceTopic: %q", got)
	}
	if got := governanceTopic("no-doing-card", "kanban-gate"); got != "governance-card-gate" {
		t.Fatalf("unexpected governanceTopic: %q", got)
	}
	if err := domainext.ValidateRecallRequest(domainext.EpisodeRecallRequest{
		CorrelationID: "rcp-test",
		Workspace:     "ukar",
		Topic:         checkpointTopic("CD-45", ""),
		Query:         "",
		MaxHits:       1,
		MaxBytes:      512,
	}); err != nil {
		t.Fatalf("checkpoint topic failed recall validation: %v", err)
	}
}

