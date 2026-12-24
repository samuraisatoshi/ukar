package kbhttp

// rc_rev_test.go — content rev, if_rev reads, legacy formats and the
// assign-sprint align signal (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// briefRev reads the object's brief rev through the HTTP route.
func briefRev(t *testing.T, f *rcFixture, path, id string) string {
	t.Helper()
	code, body := f.post(t, path, `{"id":"`+id+`","format":"brief"}`)
	var out struct {
		Rev string `json:"rev"`
	}
	if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || !revRE.MatchString(out.Rev) {
		t.Fatalf("brief %s %s: %d %s", path, id, code, body)
	}
	return out.Rev
}

// TestRev_ChangesOnEveryWriteKind: rev before != rev after for every write;
// the receipt rev equals the rev of the next read; two reads agree.
func TestRev_ChangesOnEveryWriteKind(t *testing.T) {
	const cardGet, taskGet = "/tools/kanban.card-get", "/tools/cardtask.get"
	cases := []struct{ name, path, body, read, id string }{
		{"criteria-add", "/tools/kanban.card-criteria-add", `{"id":"CD-RC-1","description":"new"}`, cardGet, "CD-RC-1"},
		{"criteria-meet", "/tools/kanban.card-criteria-meet", `{"id":"CD-RC-1","index":1}`, cardGet, "CD-RC-1"},
		{"field-set", "/tools/kanban.card-field-set", `{"id":"CD-RC-1","key":"metadata.k","value":"v"}`, cardGet, "CD-RC-1"},
		{"update", "/tools/kanban.card-update", `{"id":"CD-RC-1","title":"t2","description":"d2"}`, cardGet, "CD-RC-1"},
		{"assign", "/tools/kanban.card-assign", `{"id":"CD-RC-1","agent":"a2"}`, cardGet, "CD-RC-1"},
		{"assign-epic", "/tools/kanban.card-assign-epic", `{"id":"CD-RC-1","epic_id":"EP-2"}`, cardGet, "CD-RC-1"},
		{"assign-sprint", "/tools/kanban.card-assign-sprint", `{"id":"CD-RC-1","sprint_id":"SP-PLAN"}`, cardGet, "CD-RC-1"},
		{"depends-on", "/tools/kanban.card-depends-on", `{"id":"CD-RC-1","depends_on":"CD-X"}`, cardGet, "CD-RC-1"},
		{"array-op", "/tools/kanban.card-array-op", `{"id":"CD-RC-1","array":"ac","op":"add","value":"v"}`, cardGet, "CD-RC-1"},
		{"move", "/tools/kanban.card-move", `{"id":"CD-RC-1","to":"review"}`, cardGet, "CD-RC-1"},
		{"cardtask-update", "/tools/cardtask.update", `{"id":"CT-RC-2","worktree_path":"/tmp/wt2"}`, taskGet, "CT-RC-2"},
		{"cardtask-validate", "/tools/cardtask.validate", `{"id":"CT-RC-2","approved":false,"report":"r2"}`, taskGet, "CT-RC-2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newRCFixture(t)
			before := briefRev(t, f, c.read, c.id)
			if again := briefRev(t, f, c.read, c.id); again != before {
				t.Fatalf("two reads differ: %s vs %s", before, again)
			}
			code, body := f.post(t, c.path, withField(c.body, "format", "receipt"))
			if code != http.StatusOK {
				t.Fatalf("write status=%d body=%s", code, body)
			}
			after := briefRev(t, f, c.read, c.id)
			if after == before {
				t.Fatalf("rev did not change after %s: %s", c.name, after)
			}
			if rc := decodeReceipt(t, body); rc.Rev != after {
				t.Fatalf("receipt rev %s != next read rev %s", rc.Rev, after)
			}
		})
	}
}

// TestIfRev_UnchangedChangedWrongEmpty covers card-get, cardtask.get and sprint-get.
func TestIfRev_UnchangedChangedWrongEmpty(t *testing.T) {
	cases := []struct{ path, id, write, writeBody string }{
		{"/tools/kanban.card-get", "CD-RC-1", "/tools/kanban.card-criteria-add", `{"id":"CD-RC-1","description":"c3"}`},
		{"/tools/cardtask.get", "CT-RC-2", "/tools/cardtask.update", `{"id":"CT-RC-2","worktree_path":"/tmp/x"}`},
		{"/tools/kanban.sprint-get", "SP-PLAN", "/tools/kanban.sprint-activate", `{"id":"SP-PLAN"}`},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			f := newRCFixture(t)
			rev := briefRev(t, f, c.path, c.id)
			_, body := f.post(t, c.path, `{"id":"`+c.id+`","if_rev":"`+rev+`"}`)
			want := `{"unchanged":true,"rev":"` + rev + `"}`
			if strings.TrimSpace(body) != want || len(want) > 80 {
				t.Fatalf("unchanged: got %s want %s", body, want)
			}
			if code, out := f.post(t, c.write, c.writeBody); code != http.StatusOK {
				t.Fatalf("write: %d %s", code, out)
			}
			_, body = f.post(t, c.path, `{"id":"`+c.id+`","if_rev":"`+rev+`"}`)
			if strings.Contains(body, "unchanged") || !strings.Contains(body, `"rev":"`) || strings.Contains(body, `"rev":"`+rev) {
				t.Fatalf("changed object must answer the brief with the new rev: %s", body)
			}
			_, body = f.post(t, c.path, `{"id":"`+c.id+`","if_rev":"000000000000"}`)
			if strings.Contains(body, "unchanged") || !strings.Contains(body, `"rev":"`) {
				t.Fatalf("wrong rev must answer the brief: %s", body)
			}
			_, emptyBody := f.post(t, c.path, `{"id":"`+c.id+`","if_rev":""}`)
			_, plainBody := f.post(t, c.path, `{"id":"`+c.id+`"}`)
			if emptyBody != plainBody {
				t.Fatalf("empty if_rev must behave as no if_rev\n got: %s\nwant: %s", emptyBody, plainBody)
			}
		})
	}
}

// TestLegacyFormats: card-get keeps format=text (body and query) with today's meaning.
func TestLegacyFormats(t *testing.T) {
	f := newRCFixture(t)
	want := `{"text":"` + strings.ReplaceAll(cardText(f.cards.cards["CD-RC-1"]), "\n", `\n`) + `"}`
	for _, path := range []string{"/tools/kanban.card-get", "/tools/kanban.card-get?format=text"} {
		body := `{"id":"CD-RC-1","format":"text"}`
		if strings.Contains(path, "?") {
			body = `{"id":"CD-RC-1"}`
		}
		code, out := f.post(t, path, body)
		if code != http.StatusOK || strings.TrimSpace(out) != want {
			t.Fatalf("%s: %d\n got: %s\nwant: %s", path, code, out, want)
		}
	}
	for _, path := range []string{"/tools/cardtask.get", "/tools/kanban.sprint-get", "/tools/kanban.card-move"} {
		if code, _ := f.post(t, path, `{"id":"CD-RC-1","to":"review","format":"text"}`); code != http.StatusBadRequest {
			t.Fatalf("%s: text is not legacy there, status=%d", path, code)
		}
	}
}

// TestAssignSprintAlign: align only when the core would have warned.
func TestAssignSprintAlign(t *testing.T) {
	_, body := newRCFixture(t).post(t, "/tools/kanban.card-assign-sprint", `{"id":"CD-RC-1","sprint_id":"SP-PLAN","format":"receipt"}`)
	rc := decodeReceipt(t, body)
	if rc.Align == nil || *rc.Align >= 0.2 || rc.Warn != "" {
		t.Fatalf("low alignment must carry align: %s", body)
	}
	_, body = newRCFixture(t).post(t, "/tools/kanban.card-assign-sprint", `{"id":"CD-RC-1","sprint_id":"SP-RC","format":"receipt"}`)
	if rc = decodeReceipt(t, body); rc.Align != nil || strings.Contains(body, "align") {
		t.Fatalf("aligned card must not carry align: %s", body)
	}
	if len(strings.TrimSpace(body)) > shape.MaxReceiptChars {
		t.Fatalf("receipt over budget: %s", body)
	}
}
