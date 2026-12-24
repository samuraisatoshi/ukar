// CD-TOOLNAME-HOST-FORMATS: cardtask.get / move / create / update answer with the
// contract's allowed tools spelled for Claude Code and for OpenCode.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

var hostsClaudeTools = []string{"mcp__ukar-code__file_read", "mcp__ukar-system__system_bash"}

func storeWithToolsTask(t *testing.T, id string) *fakeDiscardStore {
	t.Helper()
	contract, err := domain.NewTaskContract(id, "CD-HOSTS-TEST", "summary",
		domain.Unit{Type: domain.UnitClass, Name: "Foo"}, nil, nil, nil,
		[]string{"given/when/then"}, nil, hostsClaudeTools, nil)
	if err != nil {
		t.Fatalf("NewTaskContract: %v", err)
	}
	task, err := domain.NewCardTask(id, contract, time.Now())
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}
	store := newFakeDiscardStore()
	if err := store.Save(context.Background(), task); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return store
}

// assertBothHosts decodes a cardtask answer and checks the derived lists.
func assertBothHosts(t *testing.T, what string, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, body = %s", what, w.Code, w.Body.String())
	}
	var got struct {
		Contract struct {
			AllowedTools       []string `json:"allowed_tools"`
			AllowedToolsByHost struct {
				ClaudeCode []string `json:"claude_code"`
				OpenCode   []string `json:"opencode"`
			} `json:"allowed_tools_by_host"`
		} `json:"contract"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s: decode %s: %v", what, w.Body.String(), err)
	}
	if !reflect.DeepEqual(got.Contract.AllowedTools, hostsClaudeTools) {
		t.Errorf("%s: stored allowed_tools changed: %v", what, got.Contract.AllowedTools)
	}
	if !reflect.DeepEqual(got.Contract.AllowedToolsByHost.ClaudeCode, hostsClaudeTools) {
		t.Errorf("%s: claude_code = %v, want %v", what, got.Contract.AllowedToolsByHost.ClaudeCode, hostsClaudeTools)
	}
	wantOpenCode := []string{"ukar-code_file_read", "ukar-system_system_bash"}
	if !reflect.DeepEqual(got.Contract.AllowedToolsByHost.OpenCode, wantOpenCode) {
		t.Errorf("%s: opencode = %v, want %v", what, got.Contract.AllowedToolsByHost.OpenCode, wantOpenCode)
	}
}

func postTo(route string, handle http.HandlerFunc, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, route, bytes.NewReader([]byte(body)))
	w := httptest.NewRecorder()
	handle(w, req)
	return w
}

func TestCardTaskAnswers_CarryAllowedToolsForBothHosts(t *testing.T) {
	store := storeWithToolsTask(t, "CT-H-1")
	h := NewCardTaskHandlers(func(string) domain.CardTaskRepository { return store }, "ws")

	assertBothHosts(t, "get", postTo("/tools/cardtask.get", h.handleGet, `{"id":"CT-H-1"}`))
	assertBothHosts(t, "move", postTo("/tools/cardtask.move", h.handleMove, `{"id":"CT-H-1","to":"ready"}`))
	assertBothHosts(t, "update", postTo("/tools/cardtask.update", h.handleUpdate, `{"id":"CT-H-1","worktree_path":"/w"}`))
}
