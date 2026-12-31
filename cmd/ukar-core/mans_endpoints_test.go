package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

type fakeV15Port struct {
	domainext.EpisodicMemoryPort
	precheckResp   domainext.PrecheckResponse
	quarantineResp domainext.QuarantineReviewResponse
}

func (f fakeV15Port) EpisodeRecall(context.Context, domainext.EpisodeRecallRequest) (domainext.EpisodeRecallResponse, error) {
	return domainext.EpisodeRecallResponse{OK: true}, nil
}

func (f fakeV15Port) Precheck(context.Context, domainext.PrecheckRequest) (domainext.PrecheckResponse, error) {
	return f.precheckResp, nil
}

func (f fakeV15Port) QuarantineReview(context.Context, domainext.QuarantineReviewRequest) (domainext.QuarantineReviewResponse, error) {
	return f.quarantineResp, nil
}

func (f fakeV15Port) Close() error { return nil }

func TestMansEndpoints_DisabledFailOpen(t *testing.T) {
	mux := http.NewServeMux()
	registerMansEndpoints(coreDeps{workspaceID: "ukar"}, mux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/episodic.precheck", bytes.NewBufferString(`{"topic":"wal-replay","action":"skip tail"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var pc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pc); err != nil {
		t.Fatal(err)
	}
	if pc["enabled"] != false || pc["verdict"] != "ALLOW" || pc["source"] != "disabled" {
		t.Fatalf("unexpected disabled precheck: %+v", pc)
	}

	recQ := httptest.NewRecorder()
	reqQ := httptest.NewRequest(http.MethodPost, "/tools/episodic.quarantine-review", bytes.NewBufferString(`{"op":"list"}`))
	mux.ServeHTTP(recQ, reqQ)
	if recQ.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", recQ.Code, recQ.Body.String())
	}
	var qr map[string]any
	if err := json.Unmarshal(recQ.Body.Bytes(), &qr); err != nil {
		t.Fatal(err)
	}
	if qr["enabled"] != false || qr["ok"] != true {
		t.Fatalf("unexpected disabled quarantine-review: %+v", qr)
	}
}

func TestMansEndpoints_EnabledV15(t *testing.T) {
	rt := newMansRuntime(fakeV15Port{
		precheckResp: domainext.PrecheckResponse{
			OK: true, Verdict: "BLOCK", RiskBP: 8100, JEPALoaded: 1,
			Antigens: []domainext.PrecheckAntigen{{ID: "ag-1", Summary: "corrupt tail"}},
			Source:   "mans_precheck",
		},
		quarantineResp: domainext.QuarantineReviewResponse{
			OK: true, Op: "promote", ClaimID: 9, Promoted: true, EpistemicGrade: "OBSERVED_FACT",
		},
	}, nil)
	defer func() { _ = rt.Close() }()

	mux := http.NewServeMux()
	registerMansEndpoints(coreDeps{workspaceID: "ukar", mans: rt}, mux)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/episodic.precheck", bytes.NewBufferString(`{"topic":"CD-99","action":"wal replay"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"verdict":"BLOCK"`) || !strings.Contains(rec.Body.String(), `"jepa_loaded":1`) {
		t.Fatalf("unexpected enabled precheck: %d %s", rec.Code, rec.Body.String())
	}

	recQ := httptest.NewRecorder()
	reqQ := httptest.NewRequest(http.MethodPost, "/tools/episodic.quarantine-review", bytes.NewBufferString(`{"op":"promote","claim_id":9}`))
	mux.ServeHTTP(recQ, reqQ)
	if recQ.Code != http.StatusOK || !strings.Contains(recQ.Body.String(), `"promoted":true`) || !strings.Contains(recQ.Body.String(), `"OBSERVED_FACT"`) {
		t.Fatalf("unexpected enabled quarantine-review: %d %s", recQ.Code, recQ.Body.String())
	}
}

func TestFormatEpisodicBriefMarkdown(t *testing.T) {
	if got := FormatEpisodicBriefMarkdown(EpisodicBrief{Enabled: true, PrecheckVerdict: "ALLOW"}, "ukar-CD-1"); got != "" {
		t.Fatalf("expected empty markdown when no signal, got %q", got)
	}
	got := FormatEpisodicBriefMarkdown(EpisodicBrief{
		Enabled: true, CanonicalTopic: "wal-replay", PrecheckVerdict: "CAUTION", RiskBP: 5500,
		ActiveAntigens: []string{"check CRC32C tail"}, ResidentSummary: "fsync parent dir",
	}, "ukar-CD-1")
	for _, want := range []string{"wal-replay", "CAUTION", "5500", "check CRC32C tail", "fsync parent dir", "ukar-CD-1-<op>-<seq>"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in brief: %s", want, got)
		}
	}
}
