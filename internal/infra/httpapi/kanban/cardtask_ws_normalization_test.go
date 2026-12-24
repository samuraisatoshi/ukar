// Package kbhttp — regression test for CD-UKAR-WS-ID-NORMALIZATION: before
// WithCanonicalWS, cardtask.list (and every other cardtask.* endpoint) scoped
// itself ONLY via the X-Ukar-Workspace header with no normalization — a
// roster-derived identity in a different case than the canonically-stored
// workspace id ("AGENT-C" vs "agent-c") resolved to a DIFFERENT, empty
// per-workspace store, so an agent's own card-tasks were invisible to its own
// session despite an active card/task.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

func TestCardTaskHandlers_HandleList_CaseInsensitiveWorkspaceHeader(t *testing.T) {
	store := &fakeCTStore{}
	repos := map[string]*fakeCTStore{"agent-c": store}
	repoFor := func(ws string) domain.CardTaskRepository { return repos[ws] }

	canonicalWS := func(_ context.Context, raw string) string {
		if raw == "AGENT-C" {
			return "agent-c"
		}
		return raw
	}

	h := NewCardTaskHandlers(repoFor, "agent-c").WithCanonicalWS(canonicalWS)

	createReq := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-NORM-1", "CD-UKAR-WS-ID-NORMALIZATION", "")))
	createReq.Header.Set("X-Ukar-Workspace", "agent-c")
	h.handleCreate(httptest.NewRecorder(), createReq)
	if len(store.saved) != 1 {
		t.Fatalf("setup: expected 1 task saved under agent-c, got %d", len(store.saved))
	}

	// The reported scenario: the SAME agent, same card, but the session's
	// roster-derived header arrives upper-cased. Before the fix this resolved
	// to a different (nil/empty) repo, so ListByCard returned empty here —
	// the symptom was "card-task invisible, edit gate blocked despite an
	// active card/task".
	listReqBody, err := json.Marshal(struct {
		CardID string `json:"card_id"`
	}{CardID: "CD-UKAR-WS-ID-NORMALIZATION"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	listReq := httptest.NewRequest(http.MethodPost, "/tools/cardtask.list", bytes.NewReader(listReqBody))
	listReq.Header.Set("X-Ukar-Workspace", "AGENT-C")
	w := httptest.NewRecorder()

	h.handleList(w, listReq)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var out []ctSummary
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(out) != 1 || out[0].ID != "CT-NORM-1" {
		t.Fatalf("cardtask.list with mis-cased header = %+v, want the single task created under the canonical workspace", out)
	}
}
