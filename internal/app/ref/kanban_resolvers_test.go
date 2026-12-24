package ref

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// fakeTasks is keyed by workspace then task id, so isolation is visible.
type fakeTasks struct {
	ws    string
	data  map[string]map[string]cardtask.CardTask
	fails error
}

func (f fakeTasks) Get(_ context.Context, id string) (cardtask.CardTask, error) {
	if f.fails != nil {
		return cardtask.CardTask{}, f.fails
	}
	t, ok := f.data[f.ws][id]
	if !ok {
		return cardtask.CardTask{}, cardtask.ErrNotFound
	}
	return t, nil
}

type fakeCards struct {
	ws   string
	data map[string]map[string]kanban.Card
}

func (f fakeCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.data[f.ws][id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}

func TestCardTaskResolver(t *testing.T) {
	task := cardtask.CardTask{ID: "T1", CardID: "CD-1", ValidationReport: "line one\nline two\n",
		Contract: cardtask.TaskContract{CardID: "CD-1", CardSummary: "summary"}}
	noReport := cardtask.CardTask{ID: "T2", CardID: "CD-1"}
	data := map[string]map[string]cardtask.CardTask{"WS": {"T1": task, "T2": noReport}}
	var failWith error
	r := NewCardTaskResolver(func(ws string) CardTaskGetter { return fakeTasks{ws: ws, data: data, fails: failWith} })
	mine := Scope{WorkspaceID: "WS"}

	wantContract, _ := json.MarshalIndent(task.Contract, "", "  ")
	cases := []struct {
		name    string
		scope   Scope
		id      string
		want    string
		wantErr error
	}{
		{"report", mine, "T1:report", task.ValidationReport, nil},
		{"contract is indented json", mine, "T1:contract", string(wantContract) + "\n", nil},
		{"no report yet", mine, "T2:report", "", ErrUnknownRef},
		{"missing task", mine, "T9:report", "", ErrUnknownRef},
		{"other workspace sees nothing", Scope{WorkspaceID: "OTHER"}, "T1:report", "", ErrUnknownRef},
		{"unknown part", mine, "T1:diff", "", ErrBadRef},
		{"no part", mine, "T1", "", ErrBadRef},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := r.Read(context.Background(), tc.scope, tc.id, 0, 0)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if err == nil && c.Text != tc.want {
				t.Fatalf("text = %q, want %q", c.Text, tc.want)
			}
		})
	}

	failWith = errors.New("db down")
	_, err := r.Read(context.Background(), mine, "T1:report", 0, 0)
	if err == nil || errors.Is(err, ErrUnknownRef) || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("repo failure must surface with context, got %v", err)
	}
}

func TestCardResolver(t *testing.T) {
	card := kanban.Card{ID: "CD-1", Description: "scope line one\nscope line two", Criteria: []kanban.Criterion{
		{Description: "first", Met: true},
		{Description: "second\nwraps", Met: false},
	}}
	data := map[string]map[string]kanban.Card{"WS": {"CD-1": card, "CD-0": {ID: "CD-0"}}}
	r := NewCardResolver(func(ws string) CardGetter { return fakeCards{ws: ws, data: data} })
	cases := []struct {
		name    string
		scope   Scope
		id      string
		limit   int
		want    string
		wantErr error
	}{
		{"criteria one per line", Scope{WorkspaceID: "WS"}, "CD-1:criteria", 0, "0 [x] first\n1 [ ] second wraps\n", nil},
		{"paged", Scope{WorkspaceID: "WS"}, "CD-1:criteria", 1, "0 [x] first\n", nil},
		{"no criteria", Scope{WorkspaceID: "WS"}, "CD-0:criteria", 0, "", nil},
		{"description text", Scope{WorkspaceID: "WS"}, "CD-1:description", 0, "scope line one\nscope line two", nil},
		{"description paged", Scope{WorkspaceID: "WS"}, "CD-1:description", 1, "scope line one\n", nil},
		{"no description", Scope{WorkspaceID: "WS"}, "CD-0:description", 0, "", ErrUnknownRef},
		{"description of another workspace", Scope{WorkspaceID: "X"}, "CD-1:description", 0, "", ErrUnknownRef},
		{"missing card", Scope{WorkspaceID: "WS"}, "CD-9:criteria", 0, "", ErrUnknownRef},
		{"other workspace", Scope{WorkspaceID: "X"}, "CD-1:criteria", 0, "", ErrUnknownRef},
		{"unknown part", Scope{WorkspaceID: "WS"}, "CD-1:title", 0, "", ErrBadRef},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := r.Read(context.Background(), tc.scope, tc.id, 0, tc.limit)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if err == nil && c.Text != tc.want {
				t.Fatalf("text = %q, want %q", c.Text, tc.want)
			}
		})
	}
}
