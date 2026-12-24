package deployhttp

// reveng_brief_account_test.go — the notes and the account gaps in the answer of deploy.reverse-engineer
// (CD-DEPLOY-SA-DRIFT-GATE, task T03).

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func accountReport() deploy.ReverseEngineerReport {
	live := deploy.LiveServiceConfig{Found: true, State: deploy.LiveStateRead, ServiceAccount: "web-sa@p.iam.gserviceaccount.com"}
	return deploy.ReverseEngineerReport{
		Env: "dev", Provider: "gcp", Project: "acme-api-dev", Region: "us-central1",
		Services: []deploy.ServiceAudit{
			{Service: "drift", Live: live, Gaps: []string{"service account differs: the manifest declares a and the live revision uses b"}},
			{Service: "noted", Live: live, Notes: []string{"the manifest declares no service account"}},
			{Service: "clean", Live: live},
		},
	}
}

func TestHandleReverseEngineer_FullKeepsTheNotesAndTheAccountGap(t *testing.T) {
	rec := callRevEngBody(t, stateRevEng{report: accountReport()}, false, `{`+revEngBase+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"notes":["the manifest declares no service account"]`) {
		t.Errorf("the full answer must carry the notes: %s", body)
	}
	if !strings.Contains(body, "service account differs") {
		t.Errorf("the full answer must carry the account gap: %s", body)
	}
}

func TestHandleReverseEngineer_BriefCountsTheNotesAndTheAccountGaps(t *testing.T) {
	rec := callRevEngBody(t, stateRevEng{report: accountReport()}, false, `{`+revEngBase+`,"format":"brief"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		DriftItems int    `json:"drift_items"`
		Next       string `json:"next"`
		Services   []struct {
			Service string `json:"service"`
			Gaps    int    `json:"gaps"`
			Notes   int    `json:"notes"`
		} `json:"services"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.DriftItems != 1 {
		t.Errorf("drift_items = %d, want 1: a note is not drift", out.DriftItems)
	}
	got := map[string][2]int{}
	for _, s := range out.Services {
		got[s.Service] = [2]int{s.Gaps, s.Notes}
	}
	if got["drift"] != [2]int{1, 0} || got["noted"] != [2]int{0, 1} || got["clean"] != [2]int{0, 0} {
		t.Errorf("gaps and notes per service = %v", got)
	}
	if !strings.Contains(out.Next, "notes") {
		t.Errorf("the hint must say that the detail holds the notes: %q", out.Next)
	}
	// A service with no note has no notes key: the brief stays as small as before.
	if strings.Count(rec.Body.String(), `"notes"`) != 1 {
		t.Errorf("only the service with a note may carry the notes key: %s", rec.Body.String())
	}
}
