package kbhttp

// rc_pointers_test.go: a brief must keep what an agent needs or point to it
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT, data quality of the brief shapes).

import (
	"encoding/json"
	"strings"
	"testing"
)

// getBudgetTokens is the budget of the get class: tokens are characters divided by 4.
const getBudgetTokens = 300

func keysOf(t *testing.T, raw string) map[string]bool {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("answer is not a JSON object: %v (%s)", err, raw)
	}
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

// droppedBy lists the keys of the full answer that the brief answer does not carry.
func droppedBy(full, brief map[string]bool) []string {
	var out []string
	for k := range full {
		if !brief[k] {
			out = append(out, k)
		}
	}
	return out
}

// The cardtask brief points to the contract, and to the report once a report exists.
func TestBriefReads_TaskCarriesContractAndReportRefs(t *testing.T) {
	f := newRCFixture(t)
	_, body := f.post(t, "/tools/cardtask.get", `{"id":"CT-RC-2","format":"brief"}`)
	k := keysOf(t, body)
	if !k["contract_ref"] || k["report_ref"] {
		t.Fatalf("brief without a report must carry contract_ref only: %s", body)
	}
	task := f.tasks.tasks["CT-RC-2"]
	task.ValidationReport = "approved: all criteria met"
	f.tasks.tasks["CT-RC-2"] = task
	_, body = f.post(t, "/tools/cardtask.get", `{"id":"CT-RC-2","format":"brief"}`)
	if !strings.Contains(body, `"report_ref":"ref:cardtask:CT-RC-2:report"`) || !strings.Contains(body, `"contract_ref":"ref:cardtask:CT-RC-2:contract"`) {
		t.Fatalf("brief with a report must carry both refs: %s", body)
	}
}

// A long description is cut in the brief and fully served behind description_ref.
func TestBriefReads_CardDescriptionCutAndRef(t *testing.T) {
	f := newRCFixture(t)
	long := strings.Repeat("scope sentence. ", 60)
	card := f.cards.cards["CD-RC-1"]
	card.Description, card.Agent = long, "AGENT-RC"
	f.cards.cards["CD-RC-1"] = card
	_, body := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","format":"brief"}`)
	var b cardBrief
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("brief is not JSON: %v", err)
	}
	if b.Agent != "AGENT-RC" || b.DescriptionRef != "ref:card:CD-RC-1:description" {
		t.Fatalf("brief must carry the assignee and description_ref: %s", body)
	}
	if n := len([]rune(b.Description)); n > briefDescriptionChars+1 || !strings.HasSuffix(b.Description, "…") {
		t.Fatalf("description is not cut to %d runes: %d", briefDescriptionChars, n)
	}
	if tokens := len(body) / 4; tokens > getBudgetTokens {
		t.Fatalf("card brief is %d tokens, the get budget is %d", tokens, getBudgetTokens)
	}
}

// A short description has no ref: the brief already holds all of it.
func TestBriefReads_ShortDescriptionHasNoRef(t *testing.T) {
	f := newRCFixture(t)
	_, body := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","format":"brief"}`)
	k := keysOf(t, body)
	if k["description_ref"] || !k["description"] {
		t.Fatalf("short description must be inline with no ref: %s", body)
	}
}

// Guard: every key that a brief drops must have a way back, named here. A new dropped
// key without a way back fails the test, so no brief can lose a fact in silence.
func TestBriefReads_EveryDroppedFieldHasAWayBack(t *testing.T) {
	f := newRCFixture(t)

	cardWayBack := map[string]string{
		"criteria":     "criteria_ref (count in criteria)",
		"created_at":   "full:true",
		"workspace_id": "the caller sent it",
		"depends_on":   "full:true",
		"blocks":       "full:true",
		"scope_doc":    "full:true",
		"branch":       "full:true",
	}
	_, fullCard := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1"}`)
	_, briefCard := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","format":"brief"}`)
	for _, k := range droppedBy(keysOf(t, fullCard), keysOf(t, briefCard)) {
		if cardWayBack[k] == "" {
			t.Errorf("card brief drops %q and no way back is named", k)
		}
	}

	taskWayBack := map[string]string{
		"contract":          "contract_ref",
		"validation_report": "report_ref",
		"created_at":        "full:true",
		"started_at":        "full:true",
		"validated_at":      "full:true",
		"discarded_at":      "full:true",
	}
	_, fullTask := f.post(t, "/tools/cardtask.get", `{"id":"CT-RC-2"}`)
	_, briefTask := f.post(t, "/tools/cardtask.get", `{"id":"CT-RC-2","format":"brief"}`)
	for _, k := range droppedBy(keysOf(t, fullTask), keysOf(t, briefTask)) {
		if taskWayBack[k] == "" {
			t.Errorf("cardtask brief drops %q and no way back is named", k)
		}
	}
}
