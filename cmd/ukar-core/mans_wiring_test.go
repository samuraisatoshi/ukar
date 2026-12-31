package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type fakeMansCall struct {
	Op   string
	Args map[string]any
}

func startFakeMansServer(t *testing.T, recallDelay time.Duration) (*httptest.Server, *[]fakeMansCall, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var calls []fakeMansCall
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
		w.Header().Set("Mcp-Session-Id", "fake-mans-session")
		if rpc.Method == "initialize" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      rpc.ID,
				"result": map[string]any{
					"protocolVersion": "2025-03-26",
					"serverInfo":      map[string]any{"name": "mans", "version": "0.14.0"},
				},
			})
			return
		}
		args, _ := rpc.Params["arguments"].(map[string]any)
		op, _ := args["op"].(string)
		mu.Lock()
		calls = append(calls, fakeMansCall{Op: op, Args: args})
		mu.Unlock()

		var payload any
		switch op {
		case "episode_recall":
			if recallDelay > 0 {
				time.Sleep(recallDelay)
			}
			payload = domainext.EpisodeRecallResponse{
				OK:              true,
				ContractID:      domainext.EpisodicMemoryContractID,
				ContractVersion: domainext.EpisodicMemoryContractVersion,
				Op:              "episode_recall",
				Workspace:       "ukar",
				ResidentBlock:   "Always use batchEmbedContents for Gemini.",
				AntiPatterns: []domainext.EpisodicHit{{
					EpisodeID:       11,
					Topic:           "gemini-embed",
					FailedAttempt:   "Used retired text-embedding-004",
					WorkingSolution: "Use gemini-embedding-001 with outputDimensionality=768",
				}},
				LymphaticMarkers: []domainext.LymphaticMarker{
					{ID: "lm-1", AntigenID: "ag-active", Kind: "UNRESOLVED_ANTIGEN", Status: "active", Summary: "Do not loop embedContent"},
					{ID: "lm-pos", Kind: "POSITIVE_PATTERN", Specialty: "gemini-embed", Summary: "Batch embed at 100 items"},
					{ID: "lm-2", AntigenID: "ag-done", Kind: "UNRESOLVED_ANTIGEN", Status: "resolved", Summary: "Already resolved"},
				},
				Episodes: []domainext.EpisodicHit{{
					EpisodeID:       42,
					Topic:           "remote-db",
					WorkingSolution: "Run ukar-migrate before ukar-core boot",
				}},
				Total: 2,
			}
		default:
			payload = domainext.EpisodicMutationResponse{
				OK:              true,
				ContractID:      domainext.EpisodicMemoryContractID,
				ContractVersion: domainext.EpisodicMemoryContractVersion,
				Op:              op,
				EpisodeID:       42,
			}
		}
		rawText, _ := json.Marshal(payload)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(rawText)}},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &mu
}

func TestBuildMansRuntime_DisabledByDefault(t *testing.T) {
	t.Setenv("UKAR_EPISODIC_MEMORY_PLUGIN", "")
	if rt := buildMansRuntime(nil); rt != nil {
		_ = rt.Close()
		t.Fatal("expected nil mansRuntime when UKAR_EPISODIC_MEMORY_PLUGIN is unset")
	}
	var deps coreDeps
	if deps.episodicPackReader() != nil {
		t.Fatal("expected untyped nil PackEpisodicReader when mans is disabled")
	}
}

func TestMansRuntime_ContextPackRecallAndFailOpen(t *testing.T) {
	srv, calls, mu := startFakeMansServer(t, 0)
	t.Setenv("UKAR_EPISODIC_MEMORY_PLUGIN", "mans")
	t.Setenv("UKAR_MANS_MCP_CMD", "")
	t.Setenv("UKAR_MANS_UNIX_SOCK", "")
	t.Setenv("UKAR_MANS_HTTP_URL", srv.URL)
	t.Setenv("UKAR_MANS_RECALL_TIMEOUT_MS", "200")

	rt := buildMansRuntime(nil)
	if rt == nil {
		t.Fatal("expected non-nil mansRuntime when UKAR_EPISODIC_MEMORY_PLUGIN=mans")
	}
	defer func() { _ = rt.Close() }()

	deps := coreDeps{mans: rt}
	svc := ragapp.NewContextPackService(ragapp.ContextPackPorts{
		Episodic: deps.episodicPackReader(),
	})
	pack, err := svc.Assemble(context.Background(), domrag.ContextPackRequest{
		WorkspaceID: "ukar",
		Query:       "gemini embed mismatch",
		MaxTokens:   1500,
	})
	if err != nil {
		t.Fatalf("Assemble failed: %v", err)
	}
	if len(pack.Warnings) != 0 {
		t.Fatalf("expected no warnings on healthy MANS, got %v", pack.Warnings)
	}
	if len(pack.EpisodicAntigens) < 2 || len(pack.ResidentMemory) != 1 || len(pack.EpisodicLessons) < 2 {
		t.Fatalf("expected separated episodic fields, got antigens=%d resident=%d lessons=%d", len(pack.EpisodicAntigens), len(pack.ResidentMemory), len(pack.EpisodicLessons))
	}
	for _, it := range pack.EpisodicAntigens {
		if strings.Contains(it.ID, "ag-done") || strings.Contains(it.ID, "lm-pos") {
			t.Fatalf("resolved or positive marker must not be in EpisodicAntigens: %+v", it)
		}
	}
	mu.Lock()
	if len(*calls) != 1 || (*calls)[0].Op != "episode_recall" {
		t.Fatalf("expected 1 episode_recall call, got %+v", *calls)
	}
	if (*calls)[0].Args["epistemic_grade"] != domainext.GradeObservedFact {
		t.Fatalf("expected OBSERVED_FACT grade, got %v", (*calls)[0].Args["epistemic_grade"])
	}
	mu.Unlock()

	// Fail-open when MANS exceeds the 150ms ContextPack recall ceiling.
	slowSrv, _, _ := startFakeMansServer(t, 350*time.Millisecond)
	t.Setenv("UKAR_MANS_HTTP_URL", slowSrv.URL)
	slowRT := buildMansRuntime(nil)
	defer func() { _ = slowRT.Close() }()
	slowSvc := ragapp.NewContextPackService(ragapp.ContextPackPorts{Episodic: slowRT})
	slowPack, err := slowSvc.Assemble(context.Background(), domrag.ContextPackRequest{
		WorkspaceID: "ukar",
		Query:       "slow recall check",
		MaxTokens:   1000,
	})
	if err != nil {
		t.Fatalf("Assemble must fail-open on slow MANS, got err=%v", err)
	}
	if len(slowPack.Warnings) == 0 {
		t.Fatal("expected warning when MANS recall times out")
	}
}

func TestMansRuntime_AsyncLifecycleWriteHooks(t *testing.T) {
	srv, calls, mu := startFakeMansServer(t, 0)
	t.Setenv("UKAR_EPISODIC_MEMORY_PLUGIN", "mans")
	t.Setenv("UKAR_MANS_MCP_CMD", "")
	t.Setenv("UKAR_MANS_UNIX_SOCK", "")
	t.Setenv("UKAR_MANS_HTTP_URL", srv.URL)

	rt := buildMansRuntime(nil)
	if rt == nil {
		t.Fatal("expected mansRuntime")
	}

	// Consolidate before any episode exists must be a clean no-op (no invalid episode_id=0).
	rt.EnqueueSessionFinish(ctxdomain.Session{ID: "sess-empty", WorkspaceID: "no-episodes", Purpose: "noop"})

	// Hook A: failed attempt records SegmentRecord and tracks antigen_id + episode_id=42.
	rt.EnqueueFailedAttempt(ctxdomain.AttemptRecordResult{
		Attempt: ctxdomain.FailedAttempt{
			ID:               "fa-1",
			WorkspaceID:      "ukar",
			SessionID:        "sess-1",
			CardID:           "CD-42",
			TaskID:           "CT-1",
			Approach:         "Used sequential embedContent",
			ErrorSummary:     "Timed out after 170s on 128 chunks",
			ErrorFingerprint: "fp-seq-timeout",
		},
	})

	// Hook B1: card done records working_solution AND resolves the card's antigen.
	rt.EnqueueCardDone("ukar", kanban.Card{
		ID:          "CD-42",
		SprintID:    "SP-1",
		Title:       "Use Gemini batchEmbedContents",
		Description: "Sub-batch at 100 items with outputDimensionality=768",
		Criteria: []kanban.Criterion{
			{Description: "All 128 chunks embed in 2 HTTP calls", Met: true},
		},
	})

	// Hook B2: KB add records kb_lesson.
	rt.EnqueueKBEntry(kbdomain.KBEntry{
		ID:          "KB-9",
		WorkspaceID: "ukar",
		Problem:     "pgvector dimension mismatch 3072 vs 768",
		Solution:    "Send outputDimensionality=768 and L2-normalize",
	})

	// Hook C: session finish + sprint close both trigger EpisodeConsolidate(run_sleep=true).
	rt.EnqueueSessionFinish(ctxdomain.Session{
		ID:          "sess-1",
		WorkspaceID: "ukar",
		Purpose:     "Fix Gemini embedder",
		Summary:     "Fixed #24, #25, #26",
	})
	rt.EnqueueSprintClose("ukar", kanban.Sprint{
		ID:   "SP-1",
		Name: "Sprint 1",
		Goal: "Ship MANS hooks",
	})

	if err := rt.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	wantOps := []string{
		"segment_record",      // failed_attempt
		"segment_record",      // card_done
		"antigen_resolve",     // auto-resolved from failed_attempt antigen
		"segment_record",      // kb_add
		"episode_consolidate", // session_finish
		"episode_consolidate", // sprint_close
	}
	if len(*calls) != len(wantOps) {
		t.Fatalf("got %d MANS calls (%+v), want %d (%v)", len(*calls), *calls, len(wantOps), wantOps)
	}
	for i, want := range wantOps {
		if (*calls)[i].Op != want {
			t.Fatalf("call[%d] op=%q, want %q", i, (*calls)[i].Op, want)
		}
		if (*calls)[i].Args["epistemic_grade"] != domainext.GradeObservedFact {
			t.Fatalf("call[%d] epistemic_grade=%v, want OBSERVED_FACT", i, (*calls)[i].Args["epistemic_grade"])
		}
	}
	failedAntigen := (*calls)[0].Args["antigen_id"]
	resolvedAntigen := (*calls)[2].Args["antigen_id"]
	if failedAntigen == "" || failedAntigen != resolvedAntigen {
		t.Fatalf("antigen mismatch: recorded=%v resolved=%v", failedAntigen, resolvedAntigen)
	}
	if (*calls)[4].Args["run_sleep"] != true || (*calls)[5].Args["run_sleep"] != true {
		t.Fatalf("expected run_sleep=true on consolidate calls: %+v %+v", (*calls)[4].Args, (*calls)[5].Args)
	}
	if (*calls)[4].Args["episode_id"] != float64(42) {
		t.Fatalf("expected episode_id=42 on consolidate, got %v", (*calls)[4].Args["episode_id"])
	}
}
