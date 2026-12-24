package obshttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

type fakeMetricsRecorder struct {
	cmds []tokenmetrics.RecordCmd
}

func (f *fakeMetricsRecorder) Record(_ context.Context, cmd tokenmetrics.RecordCmd) (tokenmetrics.TokenRecord, error) {
	f.cmds = append(f.cmds, cmd)
	return tokenmetrics.TokenRecord{}, nil
}

const tokenUsagePayload = `{"resourceMetrics":[{"resource":{"attributes":[
  {"key":"session.id","value":{"stringValue":"sess-1"}},
  {"key":"ukar.card_id","value":{"stringValue":"CD-734"}},
  {"key":"ukar.workspace_id","value":{"stringValue":"UKAR"}}]},
"scopeMetrics":[{"metrics":[
  {"name":"claude_code.token.usage","sum":{"dataPoints":[
    {"timeUnixNano":"1000","asInt":"1200","attributes":[{"key":"type","value":{"stringValue":"input"}},{"key":"model","value":{"stringValue":"claude-opus-4-8"}}]},
    {"timeUnixNano":"1000","asInt":"450","attributes":[{"key":"type","value":{"stringValue":"output"}},{"key":"model","value":{"stringValue":"claude-opus-4-8"}}]},
    {"timeUnixNano":"1000","asInt":"99","attributes":[{"key":"type","value":{"stringValue":"cacheRead"}},{"key":"model","value":{"stringValue":"claude-opus-4-8"}}]}]}},
  {"name":"claude_code.cost.usage","sum":{"dataPoints":[
    {"timeUnixNano":"1000","asDouble":0.5,"attributes":[{"key":"model","value":{"stringValue":"claude-opus-4-8"}}]}]}}]}]}]}`

// TestOTelMetrics_RecordsTokenUsage exercises CD-734: claude_code.token.usage
// input/output points are recorded; cacheRead and other metrics are ignored;
// attribution + workspace default are applied.
func TestOTelMetrics_RecordsTokenUsage(t *testing.T) {
	rec := &fakeMetricsRecorder{}
	h := NewOTelMetricsHandler(rec, "WS-DEFAULT")

	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", strings.NewReader(tokenUsagePayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.handleMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	// Only input + output recorded (cacheRead ignored; cost.usage metric ignored).
	if len(rec.cmds) != 2 {
		t.Fatalf("recorded %d cmds, want 2 (input+output): %+v", len(rec.cmds), rec.cmds)
	}
	var gotIn, gotOut int64
	for _, c := range rec.cmds {
		gotIn += c.InputTokens
		gotOut += c.OutputTokens
		if c.CardID != "CD-734" {
			t.Errorf("CardID = %q, want CD-734", c.CardID)
		}
		if c.WorkspaceID != "UKAR" {
			t.Errorf("WorkspaceID = %q, want UKAR", c.WorkspaceID)
		}
		if c.Model != "claude-opus-4-8" {
			t.Errorf("Model = %q", c.Model)
		}
		if c.RequestID == "" {
			t.Error("RequestID empty — dedup key not derived")
		}
	}
	if gotIn != 1200 || gotOut != 450 {
		t.Fatalf("tokens in=%d out=%d, want 1200/450", gotIn, gotOut)
	}
	// Distinct synthetic request_ids per type → no false dedup collapse.
	if rec.cmds[0].RequestID == rec.cmds[1].RequestID {
		t.Errorf("input/output share RequestID %q — would dedup-collapse", rec.cmds[0].RequestID)
	}
}

// TestOTelMetrics_WorkspaceHeaderOverride confirms X-Ukar-Workspace overrides the
// boot default when resource has no ukar.workspace_id.
func TestOTelMetrics_WorkspaceHeaderOverride(t *testing.T) {
	rec := &fakeMetricsRecorder{}
	h := NewOTelMetricsHandler(rec, "WS-DEFAULT")
	payload := `{"resourceMetrics":[{"resource":{"attributes":[]},"scopeMetrics":[{"metrics":[
	  {"name":"claude_code.token.usage","sum":{"dataPoints":[
	    {"timeUnixNano":"5","asInt":"10","attributes":[{"key":"type","value":{"stringValue":"input"}}]}]}}]}]}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", strings.NewReader(payload))
	req.Header.Set("X-Ukar-Workspace", "WS-HEADER")
	w := httptest.NewRecorder()
	h.handleMetrics(w, req)

	if len(rec.cmds) != 1 || rec.cmds[0].WorkspaceID != "WS-HEADER" {
		t.Fatalf("want 1 cmd in WS-HEADER, got %+v", rec.cmds)
	}
}
