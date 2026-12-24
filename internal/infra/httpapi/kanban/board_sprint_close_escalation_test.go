// CD-KB-ORACLE-AUTOESCALATE-T02: HTTP-level coverage for the escalation
// surfacing step plugged into kanban.sprint-close (surfaceEscalationCandidates).
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	kbkbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
)

// scFakeKBRepo/scFakeLinkReader mirror kbapp's package-private test fakes —
// not importable across the package boundary, so recreated minimally here.
type scFakeKBRepo struct{ entries []kb.KBEntry }

func (r *scFakeKBRepo) Add(_ context.Context, e kb.KBEntry) (kb.KBEntry, error) { return e, nil }
func (r *scFakeKBRepo) Get(_ context.Context, id string) (kb.KBEntry, error) {
	for _, e := range r.entries {
		if e.ID == id {
			return e, nil
		}
	}
	return kb.KBEntry{}, kb.ErrNotFound
}
func (r *scFakeKBRepo) List(_ context.Context, workspaceID string, status kb.KBStatus, _ []string) ([]kb.KBEntry, error) {
	out := make([]kb.KBEntry, 0, len(r.entries))
	for _, e := range r.entries {
		if e.WorkspaceID != workspaceID || (status != "" && e.Status != status) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
func (r *scFakeKBRepo) Update(_ context.Context, _ kb.KBEntry) error { return nil }
func (r *scFakeKBRepo) Delete(_ context.Context, _ string) error    { return nil }
func (r *scFakeKBRepo) Publish(_ context.Context, _ string) error   { return nil }
func (r *scFakeKBRepo) Deprecate(_ context.Context, _ string) error { return nil }
func (r *scFakeKBRepo) Search(_ context.Context, _, _ string) ([]kb.KBEntry, error) {
	return nil, nil
}
func (r *scFakeKBRepo) GetUnindexed(_ context.Context, _ string, _ int) ([]kb.KBEntry, error) {
	return nil, nil
}
func (r *scFakeKBRepo) MarkRAGIndexed(_ context.Context, _ string, _ time.Time) error { return nil }

type scFakeLinkReader struct{}

func (scFakeLinkReader) ListBySource(_ context.Context, _, _, _ string) ([]*memory.SemanticLink, error) {
	return nil, nil
}
func (scFakeLinkReader) ListByTarget(_ context.Context, _, _, _ string) ([]*memory.SemanticLink, error) {
	return nil, nil
}

// scFakeQAAsker records every Ask call.
type scFakeQAAsker struct{ calls []sessionqa.AskCmd }

func (a *scFakeQAAsker) Ask(_ context.Context, cmd sessionqa.AskCmd) (sessionqa.QAItem, error) {
	a.calls = append(a.calls, cmd)
	return sessionqa.QAItem{EntryID: "Q001-test", Channel: cmd.Channel}, nil
}

// scFakeSprintSvc stubs only Close/Metrics — handleSprintClose never calls
// the other 11 SprintSvc methods.
type scFakeSprintSvc struct{ SprintSvc }

func (scFakeSprintSvc) Close(_ context.Context, _ string) error { return nil }
func (scFakeSprintSvc) Metrics(_ context.Context, _ string) (kbapp.SprintMetrics, error) {
	return kbapp.SprintMetrics{}, nil
}

func qualifyingSCEntry(id string) kb.KBEntry {
	return kb.KBEntry{ID: id, WorkspaceID: "WS-1", Status: kb.KBPublished, Confidence: 0.9, SuccessCount: 3}
}

func newSprintCloseTestHandlers(entries []kb.KBEntry, asker *scFakeQAAsker) *KanbanHandlers {
	repo := &scFakeKBRepo{entries: entries}
	return &KanbanHandlers{d: KanbanDeps{
		WorkspaceID: "WS-1",
		Sprint:      scFakeSprintSvc{},
		EscalationScanFactory: func(string) *kbkbapp.EscalationCandidateService {
			return kbkbapp.NewEscalationCandidateService(repo, scFakeLinkReader{})
		},
		QAAsker: asker,
	}}
}

func postSprintClose(h *KanbanHandlers) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.sprint-close", bytes.NewBufferString(`{"id":"SP-1"}`))
	rec := httptest.NewRecorder()
	h.handleSprintClose(rec, req)
	return rec
}

func TestSprintClose_EscalationSurfacing_NoCandidates(t *testing.T) {
	asker := &scFakeQAAsker{}
	h := newSprintCloseTestHandlers(nil, asker)
	rec := postSprintClose(h)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(asker.calls) != 0 {
		t.Fatalf("qa_ask called %d times, want 0 (no candidates)", len(asker.calls))
	}
	var resp sprintCloseResp
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.EscalationCandidates != 0 {
		t.Fatalf("EscalationCandidates = %d, want 0", resp.EscalationCandidates)
	}
}

func TestSprintClose_EscalationSurfacing_NCandidates_AsksHuman(t *testing.T) {
	asker := &scFakeQAAsker{}
	entries := []kb.KBEntry{qualifyingSCEntry("KB-1"), qualifyingSCEntry("KB-2")}
	h := newSprintCloseTestHandlers(entries, asker)
	rec := postSprintClose(h)

	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(asker.calls) != 1 {
		t.Fatalf("qa_ask called %d times, want 1", len(asker.calls))
	}
	call := asker.calls[0]
	if call.Channel == "" || call.Question == "" || call.TargetAgent == "" || call.AskedBy == "" || call.Slug == "" {
		t.Fatalf("AskCmd missing required field: %+v", call)
	}
	var resp sprintCloseResp
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.EscalationCandidates != 2 {
		t.Fatalf("EscalationCandidates = %d, want 2", resp.EscalationCandidates)
	}
}

func TestSprintClose_EscalationSurfacing_NilFactory_NoOp(t *testing.T) {
	h := &KanbanHandlers{d: KanbanDeps{WorkspaceID: "WS-1", Sprint: scFakeSprintSvc{}}}
	rec := postSprintClose(h)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
}
