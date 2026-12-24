package kbhttp

// rc_security_test.go — a receipt describes only the object the write changed
// (no cross-workspace read), old-code oracles for sprint-get, and stable order.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

func (f *rcFixture) otherTaskRev(t *testing.T, id string) string {
	t.Helper()
	task, err := f.otherTasks.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := taskRev(task)
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

func (f *rcFixture) otherCardRev(t *testing.T, id string) string {
	t.Helper()
	rev, err := cardRev(f.otherCards.cards[id])
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

// TestCrossWorkspace_ReceiptMatchesTheWrittenObject: header WS-RC, body
// workspace_id WS-OTHER. The receipt must describe the object the write changed.
func TestCrossWorkspace_ReceiptMatchesTheWrittenObject(t *testing.T) {
	cases := []struct {
		name, path, body, status string
		written, notWritten      func(*rcFixture, *testing.T) string
	}{
		{"cardtask.move (header ws)", "/tools/cardtask.move", `{"id":"CT-RC-1","to":"ready"}`, "ready",
			func(f *rcFixture, t *testing.T) string { return f.taskRevNow(t, "CT-RC-1") },
			func(f *rcFixture, t *testing.T) string { return f.otherTaskRev(t, "CT-RC-1") }},
		{"cardtask.update (header ws)", "/tools/cardtask.update", `{"id":"CT-RC-2","worktree_path":"/tmp/x"}`, "doing",
			func(f *rcFixture, t *testing.T) string { return f.taskRevNow(t, "CT-RC-2") },
			func(f *rcFixture, t *testing.T) string { return f.otherTaskRev(t, "CT-RC-2") }},
		{"cardtask.create (body ws, authorized by the handler)", "/tools/cardtask.create",
			`{"id":"CT-NEW","card_id":"CD-RC-1","contract":{"card_summary":"s","unit_type":"class","unit_name":"U"}}`, "draft",
			func(f *rcFixture, t *testing.T) string { return f.otherTaskRev(t, "CT-NEW") }, nil},
		{"card-move (body ws, as the write)", "/tools/kanban.card-move", `{"id":"CD-RC-1","to":"review"}`, "review",
			func(f *rcFixture, t *testing.T) string { return f.otherCardRev(t, "CD-RC-1") },
			func(f *rcFixture, t *testing.T) string { return f.cardRevNow(t, "CD-RC-1") }},
		{"gate-pass (header ws)", "/tools/kanban.gate-pass", `{"card_id":"CD-RC-1","phase":"review","name":"build","evidence":"e"}`, "passed",
			func(f *rcFixture, t *testing.T) string { return f.cardRevNow(t, "CD-RC-1") },
			func(f *rcFixture, t *testing.T) string { return f.otherCardRev(t, "CD-RC-1") }},
		{"sprint-activate (header ws)", "/tools/kanban.sprint-activate", `{"id":"SP-PLAN"}`, "active",
			func(f *rcFixture, t *testing.T) string { return f.sprintRevNow(t, "SP-PLAN") }, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newRCFixture(t)
			body := withField(withField(c.body, "workspace_id", rcOtherWS), "format", "receipt")
			code, out := f.post(t, c.path, body)
			rc := decodeReceipt(t, out)
			if code != http.StatusOK || rc.Status != c.status || rc.Warn != "" {
				t.Fatalf("status=%d receipt=%s, want status %s", code, out, c.status)
			}
			if want := c.written(f, t); rc.Rev != want {
				t.Fatalf("receipt rev %s is not the written object's rev %s", rc.Rev, want)
			}
			if c.notWritten != nil && rc.Rev == c.notWritten(f, t) {
				t.Fatalf("receipt rev matches the other workspace's object")
			}
		})
	}
	f := newRCFixture(t)
	f.post(t, "/tools/kanban.sprint-activate", `{"id":"SP-PLAN","workspace_id":"WS-OTHER","format":"receipt"}`)
	if sp, _ := f.otherSprints.GetSprint(context.Background(), "SP-PLAN"); sp.Status != "planning" {
		t.Fatalf("other workspace sprint changed: %s", sp.Status)
	}
}

// TestReadBackFailure_NoErrorTextInBody: the warn is a fixed text.
func TestReadBackFailure_NoErrorTextInBody(t *testing.T) {
	_, out := newRCFixture(t).post(t, "/tools/kanban.card-move", `{"id":"CD-GONE","to":"review","format":"receipt"}`)
	if !strings.Contains(out, `"warn":"receipt read-back failed; the write succeeded"`) {
		t.Fatalf("warn missing: %s", out)
	}
	for _, leak := range []string{"not found", "read card", "kanban:"} {
		if strings.Contains(out, leak) {
			t.Fatalf("error detail %q reached the body: %s", leak, out)
		}
	}
}

// TestSprintGet_DefaultEqualsOldCode: the old handler (3332c3db) answered
// httputil.WriteJSON(sprint); that line is the oracle for default and full.
func TestSprintGet_DefaultEqualsOldCode(t *testing.T) {
	f := newRCFixture(t)
	sp, _ := f.sprints.GetSprint(context.Background(), "SP-RC")
	old := httptest.NewRecorder()
	httputil.WriteJSON(old, http.StatusOK, sp)
	for _, body := range []string{`{"id":"SP-RC"}`, `{"id":"SP-RC","format":"full"}`} {
		if _, got := f.post(t, "/tools/kanban.sprint-get", body); got != old.Body.String() {
			t.Fatalf("%s\n got: %s\nwant: %s", body, got, old.Body.String())
		}
	}
}

// TestStableOrder_CriteriaAndDependencies: two reads give the same order and
// rev; the rev depends on the order, so a reorder is a content change.
func TestStableOrder_CriteriaAndDependencies(t *testing.T) {
	f := newRCFixture(t)
	c := f.cards.cards["CD-RC-1"]
	c.DependsOn = []string{"CD-DEP-B", "CD-DEP-A", "CD-DEP-C"}
	f.cards.cards["CD-RC-1"] = c
	_, full1 := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","full":true}`)
	_, full2 := f.post(t, "/tools/kanban.card-get", `{"id":"CD-RC-1","full":true}`)
	if full1 != full2 || !strings.Contains(full1, `"CD-DEP-B","CD-DEP-A","CD-DEP-C"`) ||
		strings.Index(full1, "ALPHA") > strings.Index(full1, "BETA") {
		t.Fatalf("order not stable across reads:\n%s\n%s", full1, full2)
	}
	rev1 := briefRev(t, f, "/tools/kanban.card-get", "CD-RC-1")
	if rev2 := briefRev(t, f, "/tools/kanban.card-get", "CD-RC-1"); rev1 != rev2 {
		t.Fatalf("rev not stable: %s %s", rev1, rev2)
	}
	c.DependsOn = []string{"CD-DEP-A", "CD-DEP-B", "CD-DEP-C"}
	f.cards.cards["CD-RC-1"] = c
	if rev3 := briefRev(t, f, "/tools/kanban.card-get", "CD-RC-1"); rev3 == rev1 {
		t.Fatal("a reorder must change the rev (order is content)")
	}
}
