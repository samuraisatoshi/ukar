package kbhttp

// rc_golden_test.go — the default (format=full) output of every shaped route
// must stay byte-identical to the output captured before the receipt contract.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rcCall is one route call with the input markers a receipt must never echo.
type rcCall struct {
	name   string
	path   string
	body   string // JSON object without the format field
	marker []string
	read   bool
}

var rcMutations = []rcCall{
	{name: "cardtask.create", path: "/tools/cardtask.create", body: `{"id":"CT-RC-NEW","card_id":"CD-RC-1","contract":{"card_summary":"ECHO-SUMMARY","unit_type":"class","unit_name":"EchoUnit","preconditions":["ECHO-PRE"],"acceptance_criteria":["ECHO-AC"]}}`, marker: []string{"ECHO-SUMMARY", "EchoUnit", "ECHO-PRE", "ECHO-AC", "SECRET"}},
	{name: "cardtask.move", path: "/tools/cardtask.move", body: `{"id":"CT-RC-1","to":"ready"}`, marker: []string{"SECRET", "ReceiptUnit"}},
	{name: "cardtask.update", path: "/tools/cardtask.update", body: `{"id":"CT-RC-2","worktree_path":"/tmp/ECHO-PATH","validation_report":"ECHO-REPORT"}`, marker: []string{"ECHO-PATH", "ECHO-REPORT", "SECRET"}},
	{name: "cardtask.validate", path: "/tools/cardtask.validate", body: `{"id":"CT-RC-2","approved":true,"report":"ECHO-VALIDATE-REPORT"}`, marker: []string{"ECHO-VALIDATE-REPORT", "SECRET", "approved"}},
	{name: "cardtask.decompose", path: "/tools/cardtask.decompose", body: `{"card_id":"CD-RC-1","units":[{"type":"class","name":"EchoAlpha","preconditions":["ECHO-PRE"]},{"type":"class","name":"EchoBeta"}]}`, marker: []string{"EchoAlpha", "EchoBeta", "ECHO-PRE", "SECRET"}},
	{name: "cardtask.integrate", path: "/tools/cardtask.integrate", body: `{"card_id":"CD-RC-9"}`, marker: []string{"SECRET", "ReceiptUnit"}},
	{name: "kanban.card-move", path: "/tools/kanban.card-move", body: `{"id":"CD-RC-1","to":"review"}`, marker: []string{"SECRET"}},
	{name: "kanban.card-assign", path: "/tools/kanban.card-assign", body: `{"id":"CD-RC-1","agent":"ECHO-AGENT"}`, marker: []string{"ECHO-AGENT", "SECRET"}},
	{name: "kanban.card-assign-epic", path: "/tools/kanban.card-assign-epic", body: `{"id":"CD-RC-1","epic_id":"EP-ECHO"}`, marker: []string{"EP-ECHO", "SECRET"}},
	{name: "kanban.card-assign-sprint", path: "/tools/kanban.card-assign-sprint", body: `{"id":"CD-RC-1","sprint_id":"SP-RC"}`, marker: []string{"SP-RC", "SECRET", "alignment"}},
	{name: "kanban.card-criteria-add", path: "/tools/kanban.card-criteria-add", body: `{"id":"CD-RC-1","description":"ECHO-CRITERION-DESC"}`, marker: []string{"ECHO-CRITERION-DESC", "SECRET"}},
	{name: "kanban.card-criteria-meet", path: "/tools/kanban.card-criteria-meet", body: `{"id":"CD-RC-1","index":1}`, marker: []string{"SECRET"}},
	{name: "kanban.card-field-set", path: "/tools/kanban.card-field-set", body: `{"id":"CD-RC-1","key":"title","value":"ECHO-FIELD-VALUE"}`, marker: []string{"ECHO-FIELD-VALUE", "title", "SECRET"}},
	{name: "kanban.card-update", path: "/tools/kanban.card-update", body: `{"id":"CD-RC-1","title":"ECHO-TITLE decision","description":"ECHO-DESC we decided an architecture trade-off"}`, marker: []string{"ECHO-TITLE", "ECHO-DESC", "kb_hint", "SECRET"}},
	{name: "kanban.card-depends-on", path: "/tools/kanban.card-depends-on", body: `{"id":"CD-RC-1","depends_on":"CD-ECHO-DEP"}`, marker: []string{"CD-ECHO-DEP", "SECRET"}},
	{name: "kanban.card-array-op", path: "/tools/kanban.card-array-op", body: `{"id":"CD-RC-1","array":"ac","op":"add","value":"ECHO-ARRAY-VALUE"}`, marker: []string{"ECHO-ARRAY-VALUE", "SECRET"}},
	{name: "kanban.gate-pass", path: "/tools/kanban.gate-pass", body: `{"card_id":"CD-RC-1","phase":"review","name":"build","evidence":"ECHO-EVIDENCE"}`, marker: []string{"ECHO-EVIDENCE", "SECRET"}},
	{name: "kanban.gate-skip", path: "/tools/kanban.gate-skip", body: `{"card_id":"CD-RC-1","phase":"review","name":"build","evidence":"ECHO-EVIDENCE"}`, marker: []string{"ECHO-EVIDENCE", "SECRET"}},
	{name: "kanban.gate-fail", path: "/tools/kanban.gate-fail", body: `{"card_id":"CD-RC-1","phase":"review","name":"build","evidence":"ECHO-EVIDENCE"}`, marker: []string{"ECHO-EVIDENCE", "SECRET"}},
	{name: "kanban.sprint-activate", path: "/tools/kanban.sprint-activate", body: `{"id":"SP-PLAN"}`, marker: []string{"Planned"}},
	{name: "kanban.sprint-close", path: "/tools/kanban.sprint-close", body: `{"id":"SP-RC"}`, marker: []string{"performance", "receipt fixture goal"}},
}

var rcReads = []rcCall{
	{name: "kanban.card-get", path: "/tools/kanban.card-get", body: `{"id":"CD-RC-1"}`, read: true},
	{name: "kanban.card-list", path: "/tools/kanban.card-list", body: `{}`, read: true},
	{name: "kanban.sprint-list", path: "/tools/kanban.sprint-list", body: `{}`, read: true},
	{name: "cardtask.get", path: "/tools/cardtask.get", body: `{"id":"CT-RC-1"}`, read: true},
	{name: "cardtask.list", path: "/tools/cardtask.list", body: `{"card_id":"CD-RC-1"}`, read: true},
}

// withField adds a top-level string field to a JSON object body.
func withField(body, key, value string) string {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), "}"))
	sep := ","
	if strings.HasSuffix(inner, "{") {
		sep = ""
	}
	return inner + sep + `"` + key + `":"` + value + `"}`
}

func rcGoldenPath(name string) string {
	return filepath.Join("testdata", "receipt_golden", name+".golden")
}

// TestReceiptContract_FullOutputUnchanged compares the default and the
// format=full output with the golden captured before the change.
// RC_UPDATE_GOLDEN=1 rewrites the golden files (only on the old code).
func TestReceiptContract_FullOutputUnchanged(t *testing.T) {
	update := os.Getenv("RC_UPDATE_GOLDEN") == "1"
	for _, c := range append(append([]rcCall{}, rcMutations...), rcReads...) {
		t.Run(c.name, func(t *testing.T) {
			code, body := newRCFixture(t).post(t, c.path, c.body)
			got := rcNormalize(body)
			if code != 200 {
				t.Fatalf("default call status=%d body=%s", code, body)
			}
			if update {
				if err := os.MkdirAll(filepath.Dir(rcGoldenPath(c.name)), 0o755); err != nil {
					t.Fatalf("mkdir golden: %v", err)
				}
				if err := os.WriteFile(rcGoldenPath(c.name), []byte(got), 0o644); err != nil {
					t.Fatalf("write golden: %v", err)
				}
				return
			}
			want, err := os.ReadFile(rcGoldenPath(c.name))
			if err != nil {
				t.Fatalf("read golden %s: %v", c.name, err)
			}
			if got != string(want) {
				t.Fatalf("default output changed\n got: %s\nwant: %s", got, want)
			}
			_, fullBody := newRCFixture(t).post(t, c.path, withField(c.body, "format", "full"))
			if rcNormalize(fullBody) != string(want) {
				t.Fatalf("format=full output differs from the old output\n got: %s\nwant: %s", rcNormalize(fullBody), want)
			}
		})
	}
}
