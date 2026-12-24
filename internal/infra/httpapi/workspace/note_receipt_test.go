package wshttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appctx "github.com/samuraisatoshi/ukar/internal/app/context"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// rcNoteRepo keeps saved notes in memory; other methods are not used here.
type rcNoteRepo struct {
	ctxdomain.NoteRepository
	saved []ctxdomain.Note
}

func (r *rcNoteRepo) Save(_ context.Context, n ctxdomain.Note) error {
	r.saved = append(r.saved, n)
	return nil
}

func postNote(t *testing.T, mux *http.ServeMux, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/context.note-add", bytes.NewBufferString(body)))
	return w.Code, w.Body.String()
}

// TestNoteAdd_ReceiptHasOnlyTheID: receipt = {ok,id}; full keeps the stored note.
func TestNoteAdd_ReceiptHasOnlyTheID(t *testing.T) {
	repo := &rcNoteRepo{}
	mux := http.NewServeMux()
	NewContextHandlers(nil, appctx.NewNoteService(repo, nil)).Register(mux)
	const content = "ECHO-NOTE-CONTENT lesson learned"

	code, body := postNote(t, mux, `{"workspaceId":"WS","content":"`+content+`","tags":["ECHO-TAG"],"format":"receipt"}`)
	if code != http.StatusOK {
		t.Fatalf("status=%d body=%s", code, body)
	}
	var rc shape.Receipt
	if err := json.Unmarshal([]byte(body), &rc); err != nil {
		t.Fatalf("receipt not JSON: %v", err)
	}
	if !rc.OK || rc.ID == "" || rc.ID != repo.saved[0].ID || len(strings.TrimSpace(body)) > shape.MaxReceiptChars {
		t.Fatalf("receipt = %s", body)
	}
	if strings.Contains(body, "ECHO") || strings.Contains(body, "WS") {
		t.Fatalf("receipt echoes the input: %s", body)
	}

	for _, extra := range []string{``, `,"format":"full"`} {
		code, body = postNote(t, mux, `{"workspaceId":"WS","content":"`+content+`"`+extra+`}`)
		var n ctxdomain.Note
		if code != http.StatusOK || json.Unmarshal([]byte(body), &n) != nil || n.Content != content {
			t.Fatalf("full shape changed: %d %s", code, body)
		}
	}
	if code, _ = postNote(t, mux, `{"workspaceId":"WS","content":"x","format":"short"}`); code != http.StatusBadRequest {
		t.Fatalf("unknown format status=%d, want 400", code)
	}
	if len(repo.saved) != 3 {
		t.Fatalf("saved %d notes, want 3 (the 400 must not write)", len(repo.saved))
	}
}

// TestNoteAdd_DefaultEqualsOldCode: the old handler (3332c3db) answered
// writeJSON(note); that line is the oracle for the default and format=full.
func TestNoteAdd_DefaultEqualsOldCode(t *testing.T) {
	repo := &rcNoteRepo{}
	mux := http.NewServeMux()
	NewContextHandlers(nil, appctx.NewNoteService(repo, nil)).Register(mux)
	for _, extra := range []string{``, `,"format":"full"`} {
		_, got := postNote(t, mux, `{"workspaceId":"WS","content":"c","tags":["a"]`+extra+`}`)
		old := httptest.NewRecorder()
		writeJSON(old, http.StatusOK, repo.saved[len(repo.saved)-1])
		if got != old.Body.String() {
			t.Fatalf("note-add%s\n got: %s\nwant: %s", extra, got, old.Body.String())
		}
	}
}

// TestNoteAdd_ReceiptDoesNotReadOtherWorkspaces: the receipt is built from the
// handler's own answer (the note it saved), never from a read in another workspace.
func TestNoteAdd_ReceiptDoesNotReadOtherWorkspaces(t *testing.T) {
	repo := &rcNoteRepo{}
	mux := http.NewServeMux()
	NewContextHandlers(nil, appctx.NewNoteService(repo, nil)).Register(mux)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tools/context.note-add",
		bytes.NewBufferString(`{"workspaceId":"WS-B","content":"c","format":"receipt"}`))
	req.Header.Set("X-Ukar-Workspace", "WS-A")
	mux.ServeHTTP(w, req)
	var rc shape.Receipt
	if err := json.Unmarshal(w.Body.Bytes(), &rc); err != nil || len(repo.saved) != 1 {
		t.Fatalf("receipt %s err %v saved %d", w.Body.String(), err, len(repo.saved))
	}
	if rc.ID != repo.saved[0].ID || rc.Rev != "" || rc.Status != "" || strings.Contains(w.Body.String(), "WS-") {
		t.Fatalf("note receipt must hold only the saved note id: %s", w.Body.String())
	}
}
