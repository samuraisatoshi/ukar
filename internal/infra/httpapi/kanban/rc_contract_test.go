package kbhttp

// rc_contract_test.go — receipt contract per mutation tool, brief reads, list
// caps and cursors (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

func decodeReceipt(t *testing.T, body string) shape.Receipt {
	t.Helper()
	var rc shape.Receipt
	if err := json.Unmarshal([]byte(body), &rc); err != nil {
		t.Fatalf("receipt is not JSON: %v (%s)", err, body)
	}
	return rc
}

// TestReceiptContract_EveryMutation: receipt and brief stay within 240 chars,
// say ok, carry the id and never echo an input or a stored field.
func TestReceiptContract_EveryMutation(t *testing.T) {
	for _, c := range rcMutations {
		for _, format := range []string{"receipt", "brief"} {
			t.Run(c.name+"/"+format, func(t *testing.T) {
				code, body := newRCFixture(t).post(t, c.path, withField(c.body, "format", format))
				if code != http.StatusOK {
					t.Fatalf("status=%d body=%s", code, body)
				}
				trimmed := strings.TrimSpace(body)
				if n := len([]rune(trimmed)); n > shape.MaxReceiptChars {
					t.Fatalf("receipt is %d chars, budget %d: %s", n, shape.MaxReceiptChars, trimmed)
				}
				for _, m := range c.marker {
					if strings.Contains(trimmed, m) {
						t.Fatalf("receipt echoes %q: %s", m, trimmed)
					}
				}
				rc := decodeReceipt(t, trimmed)
				if !rc.OK || rc.ID == "" || rc.Warn != "" {
					t.Fatalf("receipt not ok/id or has warn: %s", trimmed)
				}
				multi := c.name == "cardtask.decompose" || c.name == "cardtask.integrate"
				if !multi && !revRE.MatchString(rc.Rev) {
					t.Fatalf("receipt has no 12-hex rev: %s", trimmed)
				}
			})
		}
	}
}

var revRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

// rev helpers read the stored object after the call, as a later read would.
func (f *rcFixture) cardRevNow(t *testing.T, id string) string {
	t.Helper()
	rev, err := cardRev(f.cards.cards[id])
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

func (f *rcFixture) taskRevNow(t *testing.T, id string) string {
	t.Helper()
	task, err := f.tasks.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := taskRev(task)
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

func (f *rcFixture) sprintRevNow(t *testing.T, id string) string {
	t.Helper()
	sp, err := f.sprints.GetSprint(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := sprintRev(sp)
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

func TestReceiptContract_ShapesPerTool(t *testing.T) {
	cases := []struct {
		name, path, body string
		want             shape.Receipt
		rev              func(*rcFixture, *testing.T) string
	}{
		{"cardtask.move", "/tools/cardtask.move", `{"id":"CT-RC-1","to":"ready","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "CT-RC-1", Status: "ready"}, func(f *rcFixture, t *testing.T) string { return f.taskRevNow(t, "CT-RC-1") }},
		{"cardtask.validate", "/tools/cardtask.validate", `{"id":"CT-RC-2","approved":false,"report":"x","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "CT-RC-2", Status: "doing", ReportRef: "ref:cardtask:CT-RC-2:report"}, func(f *rcFixture, t *testing.T) string { return f.taskRevNow(t, "CT-RC-2") }},
		{"kanban.card-move", "/tools/kanban.card-move", `{"id":"CD-RC-1","to":"review","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "CD-RC-1", Status: "review"}, func(f *rcFixture, t *testing.T) string { return f.cardRevNow(t, "CD-RC-1") }},
		{"kanban.gate-pass", "/tools/kanban.gate-pass", `{"card_id":"CD-RC-1","phase":"review","name":"build","evidence":"e","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "CD-RC-1:review:build", Status: string(kanban.GatePassed)}, func(f *rcFixture, t *testing.T) string { return f.cardRevNow(t, "CD-RC-1") }},
		{"kanban.sprint-close", "/tools/kanban.sprint-close", `{"id":"SP-RC","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "SP-RC", Status: "closed"}, func(f *rcFixture, t *testing.T) string { return f.sprintRevNow(t, "SP-RC") }},
		{"cardtask.integrate", "/tools/cardtask.integrate", `{"card_id":"CD-RC-9","format":"receipt"}`,
			shape.Receipt{OK: true, ID: "CD-RC-9", Status: "integrated", N: shape.Count(2)}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newRCFixture(t)
			code, body := f.post(t, c.path, c.body)
			if code != http.StatusOK {
				t.Fatalf("status=%d body=%s", code, body)
			}
			want := c.want
			if c.rev != nil {
				want.Rev = c.rev(f, t)
			}
			gotJSON, _ := json.Marshal(decodeReceipt(t, body))
			wantJSON, _ := json.Marshal(want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("receipt\n got: %s\nwant: %s", gotJSON, wantJSON)
			}
		})
	}
}

func TestReceiptContract_DecomposeIsCompact(t *testing.T) {
	code, body := newRCFixture(t).post(t, "/tools/cardtask.decompose",
		`{"card_id":"CD-RC-1","units":[{"name":"A"},{"name":"B"}],"format":"receipt"}`)
	if code != http.StatusOK {
		t.Fatalf("status=%d body=%s", code, body)
	}
	rc := decodeReceipt(t, body)
	if rc.ID != "CD-RC-1" || rc.N == nil || *rc.N != 2 || strings.Join(rc.IDs, ",") != "T01,T02" || rc.Status != "draft" {
		t.Fatalf("decompose receipt = %s", body)
	}
}

func TestReceiptContract_DecomposeOverBudgetKeepsCount(t *testing.T) {
	tasks := make([]receiptTask, 40)
	for i := range tasks {
		tasks[i] = receiptTask{ID: fmt.Sprintf("CD-UKAR-RECEIPT-REFERENCE-CONTRACT-T%02d", i+1), Status: "draft"}
	}
	rc := compactTaskList("CD-UKAR-RECEIPT-REFERENCE-CONTRACT", tasks)
	if rc.Size() > shape.MaxReceiptChars {
		t.Fatalf("receipt over budget: %d", rc.Size())
	}
	if rc.N == nil || *rc.N != 40 || len(rc.IDs) == 0 || len(rc.IDs) >= 40 {
		t.Fatalf("want n=40 and a cut id list, got n=%v ids=%d", rc.N, len(rc.IDs))
	}
}

// TestReceiptContract_UnknownFormatIs400BeforeTheWrite: a bad format never mutates.
func TestReceiptContract_UnknownFormatIs400BeforeTheWrite(t *testing.T) {
	f := newRCFixture(t)
	for _, body := range []string{`{"id":"CT-RC-1","to":"ready","format":"xml"}`, `{"id":"CT-RC-1","to":"ready","format":3}`} {
		code, out := f.post(t, "/tools/cardtask.move", body)
		if code != http.StatusBadRequest || !strings.Contains(out, "format") {
			t.Fatalf("status=%d body=%s, want 400 about format", code, out)
		}
	}
	if task, _ := f.tasks.Get(context.Background(), "CT-RC-1"); task.Status != domain.StatusDraft {
		t.Fatalf("task moved to %s despite the 400", task.Status)
	}
	for _, path := range []string{"/tools/kanban.card-get", "/tools/kanban.card-list", "/tools/kanban.sprint-list", "/tools/cardtask.get", "/tools/cardtask.list"} {
		code, out := f.post(t, path, `{"id":"CT-RC-1","card_id":"CD-RC-1","format":"yaml"}`)
		if code != http.StatusBadRequest {
			t.Fatalf("%s: status=%d body=%s, want 400", path, code, out)
		}
	}
	if code, _ := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","format":"text"}`); code != http.StatusOK {
		t.Fatalf("card-get format=text must stay valid, got %d", code)
	}
}

// TestReceiptContract_ErrorKeepsItsShape: a failed mutation answers the error, not a receipt.
func TestReceiptContract_ErrorKeepsItsShape(t *testing.T) {
	code, body := newRCFixture(t).post(t, "/tools/cardtask.move", `{"id":"CT-RC-1","to":"integrated","format":"receipt"}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, `"error":"invalid FSM transition`) {
		t.Fatalf("status=%d body=%s", code, body)
	}
}

// TestReceiptContract_ReadBackFailureWarns: the write is done, the receipt says the read-back failed.
func TestReceiptContract_ReadBackFailureWarns(t *testing.T) {
	code, body := newRCFixture(t).post(t, "/tools/kanban.card-move", `{"id":"CD-GONE","to":"review","format":"receipt"}`)
	rc := decodeReceipt(t, body)
	if code != http.StatusOK || !rc.OK || rc.ID != "CD-GONE" || rc.Warn != shape.ReadBackWarn {
		t.Fatalf("status=%d body=%s", code, body)
	}
}

func TestBriefReads_CardAndTask(t *testing.T) {
	f := newRCFixture(t)
	_, body := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","format":"brief"}`)
	want := fmt.Sprintf(`{"id":"CD-RC-1","title":"Receipt fixture CD-RC-1","status":"doing","priority":"high","sprint_id":"SP-RC","epic_id":"EP-RC","rev":"%s","description":"SECRET-CARD-DESCRIPTION","criteria":"1/2","criteria_ref":"ref:card:CD-RC-1:criteria"}`, f.cardRevNow(t, "CD-RC-1"))
	if strings.TrimSpace(body) != want {
		t.Fatalf("card-get brief\n got: %s\nwant: %s", body, want)
	}
	_, body = f.post(t, "/tools/cardtask.get", `{"id":"CT-RC-2","format":"brief"}`)
	want = fmt.Sprintf(`{"id":"CT-RC-2","card_id":"CD-RC-1","unit_name":"ReceiptUnit","status":"doing","rev":"%s","contract_ref":"ref:cardtask:CT-RC-2:contract"}`, f.taskRevNow(t, "CT-RC-2"))
	if strings.TrimSpace(body) != want {
		t.Fatalf("cardtask.get brief\n got: %s\nwant: %s", body, want)
	}
	_, body = f.post(t, "/tools/kanban.sprint-get", `{"id":"SP-RC","format":"brief"}`)
	want = fmt.Sprintf(`{"id":"SP-RC","name":"Receipt sprint","status":"active","rev":"%s"}`, f.sprintRevNow(t, "SP-RC"))
	if strings.TrimSpace(body) != want {
		t.Fatalf("sprint-get brief\n got: %s\nwant: %s", body, want)
	}
}

func decodePage(t *testing.T, body string) shape.Page {
	t.Helper()
	var p shape.Page
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("page is not JSON: %v (%s)", err, body)
	}
	return p
}

// TestBriefLists_SprintListCapsOpenFirstAndPages walks every page with the cursor.
func TestBriefLists_SprintListCapsOpenFirstAndPages(t *testing.T) {
	f := newRCFixture(t)
	f.sprints.list = nil
	for i := 0; i < 60; i++ {
		st := kanban.SprintClosed
		if i%3 == 0 {
			st = kanban.SprintActive
		}
		f.sprints.list = append(f.sprints.list, kanban.Sprint{ID: fmt.Sprintf("SP-%02d", i), Name: strings.Repeat("n", 120), Status: st})
	}
	_, body := f.post(t, "/tools/kanban.sprint-list", `{"format":"brief"}`)
	p := decodePage(t, body)
	if p.Total != 60 || len(p.Rows) != shape.DefaultLimit || p.NextCursor != "25" {
		t.Fatalf("first page total=%d rows=%d next=%q", p.Total, len(p.Rows), p.NextCursor)
	}
	for i, row := range p.Rows[:20] {
		if !strings.Contains(row, "|active|") {
			t.Fatalf("row %d is not an open sprint: %s", i, row)
		}
	}
	if parts := strings.SplitN(p.Rows[0], "|", 3); len([]rune(parts[2])) > shape.TitleChars {
		t.Fatalf("title not cut to %d: %d", shape.TitleChars, len([]rune(parts[2])))
	}
	seen := len(p.Rows)
	for p.NextCursor != "" {
		_, body = f.post(t, "/tools/kanban.sprint-list", `{"format":"brief","cursor":"`+p.NextCursor+`"}`)
		p = decodePage(t, body)
		seen += len(p.Rows)
	}
	if seen != 60 {
		t.Fatalf("walked %d rows, want 60", seen)
	}
	if code, _ := f.post(t, "/tools/kanban.sprint-list", `{"format":"brief","cursor":"abc"}`); code != http.StatusBadRequest {
		t.Fatalf("bad cursor status=%d, want 400", code)
	}
	_, body = f.post(t, "/tools/kanban.sprint-list", `{"format":"brief","limit":5,"status":"active"}`)
	if p = decodePage(t, body); p.Total != 20 || len(p.Rows) != 5 {
		t.Fatalf("filtered page total=%d rows=%d", p.Total, len(p.Rows))
	}
}

func TestBriefLists_CardListAndTaskListCap(t *testing.T) {
	f := newRCFixture(t)
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("CD-BULK-%02d", i)
		f.cards.cards[id] = rcCard(id, kanban.StatusReady)
		task := rcTask(t, fmt.Sprintf("CT-BULK-%02d", i), "CD-RC-1", domain.StatusDraft)
		f.tasks.tasks[task.ID] = task
	}
	_, body := f.post(t, "/tools/kanban.card-list", `{"format":"brief"}`)
	p := decodePage(t, body)
	if p.Total != 32 || len(p.Rows) != 25 || p.NextCursor != "25" || strings.Contains(body, "SECRET") {
		t.Fatalf("card-list brief total=%d rows=%d next=%q", p.Total, len(p.Rows), p.NextCursor)
	}
	_, body = f.post(t, "/tools/kanban.card-list", `{"format":"brief","cursor":"25"}`)
	if p = decodePage(t, body); len(p.Rows) != 7 || p.NextCursor != "" {
		t.Fatalf("card-list last page rows=%d next=%q", len(p.Rows), p.NextCursor)
	}
	_, body = f.post(t, "/tools/cardtask.list", `{"card_id":"CD-RC-1","format":"brief","limit":10}`)
	if p = decodePage(t, body); p.Total != 32 || len(p.Rows) != 10 || p.Rows[0] != "CT-BULK-00|draft|ReceiptUnit" {
		t.Fatalf("cardtask.list brief total=%d rows=%v", p.Total, p.Rows)
	}
}

// TestWebUIBodies_DefaultEqualsFull: the bodies the web UI sends keep their
// shape, and format=full gives the same bytes (no pre-change golden for these).
func TestWebUIBodies_DefaultEqualsFull(t *testing.T) {
	cases := []struct{ path, body, mustHave string }{
		{"/tools/kanban.card-get", `{"id":"CD-RC-1","full":true}`, `"description":"SECRET-CARD-DESCRIPTION"`},
		{"/tools/kanban.sprint-list", `{"status":"active","limit":5,"offset":0}`, `"items":[`},
		{"/tools/kanban.sprint-list", `{"limit":2,"offset":1}`, `"total":3`},
		{"/tools/kanban.card-list", `{"include_done":true}`, `"CD-RC-DONE"`},
		{"/tools/cardtask.list", `{"card_id":"CD-RC-1"}`, `"unit_name":"ReceiptUnit"`},
		{"/tools/cardtask.get", `{"id":"CT-RC-1"}`, `"contract":{`},
	}
	for _, c := range cases {
		t.Run(c.path+c.body, func(t *testing.T) {
			code, def := newRCFixture(t).post(t, c.path, c.body)
			if code != http.StatusOK || !strings.Contains(def, c.mustHave) {
				t.Fatalf("default status=%d lacks %s: %s", code, c.mustHave, def)
			}
			_, full := newRCFixture(t).post(t, c.path, withField(c.body, "format", "full"))
			if full != def {
				t.Fatalf("format=full differs\n got: %s\nwant: %s", full, def)
			}
		})
	}
}
