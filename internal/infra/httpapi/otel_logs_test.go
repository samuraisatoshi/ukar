package httpapi_test

// CD-673 — unit tests for the OTLP/JSON logs receiver. Synthetic api_request
// payloads validate parsing/mapping (incl. OTLP intValue-as-string), api_request
// identification (non-token records ignored), attribution + fallbacks. Dedup is
// the repo's job (CD-670, PG-tested), so the handler calls Record per record.

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

type stubOTelSvc struct{ cmds []tokenmetrics.RecordCmd }

func (s *stubOTelSvc) Record(_ context.Context, cmd tokenmetrics.RecordCmd) (tokenmetrics.TokenRecord, error) {
	s.cmds = append(s.cmds, cmd)
	return tokenmetrics.TokenRecord{RequestID: cmd.RequestID}, nil
}

func postLogs(t *testing.T, svc httpapi.OTelLogsSvc, payload string) *http.Response {
	t.Helper()
	mux := http.NewServeMux()
	httpapi.NewOTelLogsHandler(svc, "").Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	resp, err := http.Post(srv.URL+"/v1/logs", "application/json", bytes.NewReader([]byte(payload)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	return resp
}

func TestOTelLogsHandler_RecordsApiRequest(t *testing.T) {
	svc := &stubOTelSvc{}
	// resource attrs (card/sprint/email) + 2 records: one api_request (intValue
	// tokens serialized as strings) and one non-token record (must be ignored).
	payload := `{
	  "resourceLogs": [{
	    "resource": {"attributes": [
	      {"key":"ukar.card_id","value":{"stringValue":"CD-673"}},
	      {"key":"ukar.sprint_id","value":{"stringValue":"SP-675"}},
	      {"key":"user.email","value":{"stringValue":"dev@example.com"}}
	    ]},
	    "scopeLogs": [{"logRecords": [
	      {"body":{"stringValue":"api_request"},"attributes":[
	        {"key":"request_id","value":{"stringValue":"req_abc"}},
	        {"key":"input_tokens","value":{"intValue":"1200"}},
	        {"key":"output_tokens","value":{"intValue":"345"}},
	        {"key":"model","value":{"stringValue":"claude-opus-4-8"}}
	      ]},
	      {"body":{"stringValue":"user_prompt"},"attributes":[
	        {"key":"prompt_length","value":{"intValue":"50"}}
	      ]}
	    ]}]
	  }]
	}`
	resp := postLogs(t, svc, payload)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: want 200, got %d", resp.StatusCode)
	}
	if len(svc.cmds) != 1 {
		t.Fatalf("Record calls: want 1 (only api_request), got %d", len(svc.cmds))
	}
	c := svc.cmds[0]
	if c.RequestID != "req_abc" {
		t.Errorf("RequestID=%q want req_abc", c.RequestID)
	}
	if c.InputTokens != 1200 {
		t.Errorf("InputTokens=%d want 1200 (intValue string parsed)", c.InputTokens)
	}
	if c.OutputTokens != 345 {
		t.Errorf("OutputTokens=%d want 345", c.OutputTokens)
	}
	if c.Model != "claude-opus-4-8" {
		t.Errorf("Model=%q want claude-opus-4-8", c.Model)
	}
	if c.CardID != "CD-673" || c.SprintID != "SP-675" {
		t.Errorf("attribution card=%q sprint=%q want CD-673/SP-675", c.CardID, c.SprintID)
	}
	if c.AgentID != "dev@example.com" {
		t.Errorf("AgentID=%q want dev@example.com (user.email fallback)", c.AgentID)
	}
}

func TestOTelLogsHandler_FallbacksAndReDelivery(t *testing.T) {
	svc := &stubOTelSvc{}
	// No resource attrs → agent falls back to claude-code, model to unknown.
	// Same request_id twice (OTLP re-delivery): handler records each time; dedup
	// is the repo's responsibility (CD-670), so 2 Record calls is expected here.
	payload := `{"resourceLogs":[{"resource":{"attributes":[]},"scopeLogs":[{"logRecords":[
	  {"attributes":[
	    {"key":"request_id","value":{"stringValue":"req_x"}},
	    {"key":"output_tokens","value":{"intValue":"10"}}
	  ]}
	]}]}]}`
	for i := 0; i < 2; i++ {
		resp := postLogs(t, svc, payload)
		resp.Body.Close()
	}
	if len(svc.cmds) != 2 {
		t.Fatalf("Record calls: want 2 (handler does not dedup; repo does), got %d", len(svc.cmds))
	}
	c := svc.cmds[0]
	if c.AgentID != "claude-code" {
		t.Errorf("AgentID=%q want claude-code fallback", c.AgentID)
	}
	if c.Model != "unknown" {
		t.Errorf("Model=%q want unknown default", c.Model)
	}
	if c.InputTokens != 0 || c.OutputTokens != 10 {
		t.Errorf("tokens in=%d out=%d want 0/10", c.InputTokens, c.OutputTokens)
	}
}

